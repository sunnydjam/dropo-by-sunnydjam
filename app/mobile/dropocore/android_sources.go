package dropocore

import (
	"context"
	"crypto/sha256"
	"dropocore/ownedprofile"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// Android stores independent subscriptions, not a flattened list of servers.
// Credentials and parsed nodes stay in app-private storage, never in source views.
type androidVPNSource struct {
	ID               string        `json:"id"`
	PublicCatalogID  string        `json:"public_catalog_id,omitempty"`
	Name             string        `json:"name"`
	URI              string        `json:"uri"`
	Disabled         bool          `json:"disabled"`
	ManagedIngress   string        `json:"managed_ingress,omitempty"`
	SelectedNodeID   string        `json:"selected_node_id,omitempty"`
	FavoriteNodeIDs  []string      `json:"favorite_node_ids,omitempty"`
	Nodes            []proxyConfig `json:"nodes,omitempty"`
	UpdatedAt        string        `json:"updated_at,omitempty"`
	LastRefreshError string        `json:"last_refresh_error,omitempty"`
	PendingNodes     []proxyConfig `json:"pending_nodes,omitempty"`
	PendingUpdatedAt string        `json:"pending_updated_at,omitempty"`
}

const maxAndroidVPNSources = 16

// The existing HTTPS relays have dedicated persistent slots. Direct FI/LV
// sources are generated in memory and do not evict existing subscriptions.
const maxAndroidSourceCandidates = maxAndroidVPNSources + 2
const maxAndroidRuntimeSourceCandidates = maxAndroidVPNSources + 2*12 // two owned profiles can add twelve routes each

func androidLogicalSourceCount(sources []androidVPNSource) int {
	count := 0
	for _, source := range sources {
		if !ownedprofile.IsReserve(source.PublicCatalogID) {
			count++
		}
	}
	return count
}

// Tests may inject a parser. Production uses the context-aware built-in parser.
var androidSourceParser func(string) ([]proxyConfig, error)

func androidNodeID(node proxyConfig) string {
	node.Tag, node.Name, node.Raw = "", "", ""
	data, _ := json.Marshal(node)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func androidSelectedNode(source androidVPNSource) int {
	if source.SelectedNodeID == "" {
		return 0
	}
	for i, node := range source.Nodes {
		if androidNodeID(node) == source.SelectedNodeID {
			return i
		}
	}
	return -1
}

func migrateAndroidSourcesLocked() {
	if current.VPNSources != nil {
		return
	}
	current.VPNSources = []androidVPNSource{}
	if strings.TrimSpace(current.Subscription) != "" {
		current.VPNSources = append(current.VPNSources, androidVPNSource{
			ID: "source-1", Name: "Моя подписка", URI: current.Subscription,
		})
	}
}

func removeRetiredAndroidSourcesLocked() {
	removed := isAndroidPublicSource(current.Subscription)
	kept := current.VPNSources[:0]
	for _, source := range current.VPNSources {
		if source.PublicCatalogID == androidManagedFreeSourceID || isAndroidPublicSource(source.URI) {
			removed = true
			continue
		}
		kept = append(kept, source)
	}
	if removed {
		clear(current.VPNSources[len(kept):])
		current.VPNSources = kept
		syncAndroidSubscriptionLocked()
		clearCachedConfigLocked()
	}
}

func primaryAndroidSourceLocked() *androidVPNSource {
	for i := range current.VPNSources {
		if !ownedprofile.IsReserve(current.VPNSources[i].PublicCatalogID) && !current.VPNSources[i].Disabled && !ownedAndroidSourceExpired(current.VPNSources[i]) {
			return &current.VPNSources[i]
		}
	}
	return nil
}

func androidSourceInputs(sources []androidVPNSource) []ownedprofile.Source {
	inputs := make([]ownedprofile.Source, len(sources))
	for i, s := range sources {
		inputs[i] = ownedprofile.Source{ID: s.ID, Provider: s.PublicCatalogID, URI: s.URI, Disabled: s.Disabled, ManagedIngress: s.ManagedIngress}
	}
	return inputs
}

func syncAndroidSubscriptionLocked() {
	current.Subscription, current.SubscriptionProxyCount = "", 0
	if source := primaryAndroidSourceLocked(); source != nil {
		current.Subscription = source.URI
		current.SubscriptionProxyCount = len(source.Nodes)
	}
}

func androidSourcesBusyLocked() bool {
	return current.Connected || current.ServiceState == "starting" || current.ServiceState == "disconnecting"
}

func androidSourcesViewLocked() map[string]interface{} {
	migrateAndroidSourcesLocked()
	views := make([]map[string]interface{}, 0, len(current.VPNSources))
	for _, source := range current.VPNSources {
		if ownedprofile.IsReserve(source.PublicCatalogID) {
			continue
		}
		active, response := androidLogicalSourceStatusLocked(source.ID)
		names := make([]string, 0, len(source.Nodes))
		ids := make([]string, 0, len(source.Nodes))
		for i, node := range source.Nodes {
			name := strings.TrimSpace(node.Name)
			// Never display a raw key as a server label.
			if name == "" || strings.Contains(name, "://") {
				name = fmt.Sprintf("Сервер %d", i+1)
			}
			names = append(names, name)
			ids = append(ids, androidNodeID(node))
		}
		kind := "subscription"
		if isDirectProxyLink(source.URI) {
			kind = "key"
		}
		problem := source.LastRefreshError
		publicID := source.PublicCatalogID
		if !ownedprofile.IsProvider(publicID) && (publicID != androidManagedFreeSourceID || validateAndroidManagedFreeURL(source.URI) != nil) {
			publicID = ""
		}
		if publicID == androidManagedFreeSourceID && problem != "" {
			problem = "Не удалось обновить Dropo Free. Используются сохранённые серверы, если они доступны."
		}
		if androidSelectedNode(source) < 0 {
			problem = "Выбранный сервер исчез из подписки. Выберите другой сервер."
		}
		name := source.Name
		activeIngress := ""
		managedIngress := ""
		var ingresses map[string]androidSourceResponse
		if ownedprofile.IsPrimary(publicID) {
			name = ownedprofile.DisplayName(publicID, ownedprofile.Name(publicID))
			managedIngress = ownedprofile.NormalizeIngress(publicID, source.ManagedIngress)
			if active && response.State == "ok" {
				activeIngress = ownedprofile.CandidateIngress(publicID, current.activeSourceID)
			}
			ingresses = make(map[string]androidSourceResponse)
			for _, candidate := range current.preparedSources {
				if ingress := ownedprofile.CandidateIngress(publicID, candidate.ID); ingress != "" && candidate.OwnerID == source.ID {
					ingresses[ingress] = androidSourceResponseLocked(candidate.ID)
				}
			}
		}
		views = append(views, map[string]interface{}{
			"public_catalog_id": publicID, "reference_only": ownedprofile.IsPrimary(publicID) && ownedAndroidSourceExpired(source),
			"id": source.ID, "name": name, "active_ingress": activeIngress, "managed_ingress": managedIngress, "kind": kind, "disabled": source.Disabled,
			"selected_node": androidSelectedNode(source), "node_count": len(source.Nodes),
			"node_names": names, "last_updated": source.UpdatedAt, "last_error": problem,
			"node_ids": ids, "favorite_node_ids": append([]string{}, source.FavoriteNodeIDs...),
			"active":   active,
			"response": response, "ingress_responses": ingresses,
		})
	}
	liveViews := mobileRouteViewsLocked()
	for _, view := range views {
		for k, v := range liveViews[view["id"].(string)] {
			view[k] = v
		}
	}
	return map[string]interface{}{"success": true, "sources": views, "running": current.Connected,
		"autoSelect": current.VPNSourceAutoSelect, "autoSelectSupported": true, "fallbackSupported": true}
}

// Mutations are transactional and allowed only while stopped. Network parsing
// is deliberately outside mu so a slow provider cannot block status or Stop.
func changeAndroidSources(method string, args []interface{}) string {
	if method == "RestoreManagedVPNSource" {
		if len(args) != 4 {
			return androidSourceError("Некорректный запрос восстановления профиля Dropo.")
		}
		return restoreOwnedAndroidSource(stringArg(args, 0, ""), stringArg(args, 1, ""), stringArg(args, 2, ""), stringArg(args, 3, ""))
	}
	if method == "AddManagedVPNSource" {
		if provider := stringArg(args, 0, ""); ownedprofile.IsProvider(provider) {
			return addOwnedAndroidSource(provider, stringArg(args, 2, ""), boolArg(args, 3, false))
		}
		return androidSourceError("Для Dropo Free нужен индивидуальный профиль Франции.")
	}
	mu.Lock()
	migrateAndroidSourcesLocked()
	if androidSourcesBusyLocked() {
		mu.Unlock()
		return androidSourceError("Отключите VPN перед изменением источников.")
	}
	revision := current.sourcesRevision
	autoSelect := current.VPNSourceAutoSelect
	sources := append([]androidVPNSource(nil), current.VPNSources...)
	mu.Unlock()

	find := func(id string) int {
		for i := range sources {
			if sources[i].ID == id {
				return i
			}
		}
		return -1
	}
	id := stringArg(args, 0, "")
	index := find(id)
	switch method {
	case "EnableVPNSourceAutoSelect":
		autoSelect = true
		if len(args) > 0 {
			value, ok := args[0].(bool)
			if !ok {
				return androidSourceError("Неверное состояние автовыбора.")
			}
			autoSelect = value
		}
	case "AddVPNSource":
		if androidLogicalSourceCount(sources) >= maxAndroidVPNSources || len(sources) >= maxAndroidSourceCandidates {
			return androidSourceError("Можно сохранить не более 16 источников.")
		}
		uri := strings.TrimSpace(stringArg(args, 1, ""))
		if err := validateAndroidSubscriptionLocally(uri); err != nil {
			return androidSourceError(err.Error())
		}
		for _, source := range sources {
			if source.URI == uri {
				return androidSourceError("Этот источник уже добавлен.")
			}
		}
		name := strings.TrimSpace(id)
		if name == "" {
			name = "Мой VPN"
		}
		if !validAndroidSourceDisplayName(name) {
			return androidSourceError("Используйте короткое название без ссылок и переносов строк.")
		}
		nodes, err := parseAndroidSource(uri)
		if err != nil || len(nodes) == 0 {
			return androidSourceError(androidSubscriptionTestError)
		}
		for n := 1; ; n++ {
			id = fmt.Sprintf("source-%d", n)
			if find(id) < 0 {
				break
			}
		}
		sources = append(sources, androidVPNSource{ID: id, Name: name, URI: uri, Nodes: nodes, UpdatedAt: currentTimeRFC3339()})
	case "RefreshVPNSources":
		// A failed refresh leaves the complete old pool and chosen nodes intact.
		var workers sync.WaitGroup
		limit := make(chan struct{}, 4)
		failures := make(chan bool, len(sources))
		for i := range sources {
			if sources[i].Disabled {
				continue
			}
			limit <- struct{}{}
			workers.Add(1)
			go func(i int) {
				defer workers.Done()
				defer func() { <-limit }()
				mu.Lock()
				stale := current.sourcesRevision != revision || androidSourcesBusyLocked()
				mu.Unlock()
				if stale {
					failures <- true
					return
				}
				nodes, err := parseAndroidSourceEntryContext(context.Background(), sources[i])
				if err != nil || len(nodes) == 0 {
					failures <- true
					return
				}
				sources[i].Nodes, sources[i].UpdatedAt = nodes, currentTimeRFC3339()
				sources[i].PendingNodes, sources[i].PendingUpdatedAt, sources[i].LastRefreshError = nil, "", ""
			}(i)
		}
		workers.Wait()
		if len(failures) > 0 {
			return androidSourceError("Не удалось обновить список серверов. Сохранённые источники не изменены.")
		}
	case "SetManagedIngress", "RemoveVPNSource", "SetVPNSourceEnabled", "SetVPNSourceNode", "SetVPNSourceNodeByID", "MoveVPNSource":
		if index < 0 {
			return androidSourceError("Источник не найден. Обновите список.")
		}
		switch method {
		case "SetManagedIngress":
			if len(args) != 2 {
				return androidSourceError("Не указан способ подключения.")
			}
			pref, ok := args[1].(string)
			owner := &sources[index]
			if !ok || owner.Disabled || !ownedprofile.ValidIngress(owner.PublicCatalogID, pref) || ownedAndroidSourceExpired(*owner) {
				return androidSourceError("Этот вход сейчас недоступен.")
			}
			owner.ManagedIngress = pref
			if pref == "" {
				break
			}
			order, ok := ownedprofile.Move(androidSourceInputs(sources), id, 0)
			if !ok {
				return androidSourceError("Источник больше недоступен.")
			}
			reordered := make([]androidVPNSource, len(order))
			for i, j := range order {
				reordered[i] = sources[j]
			}
			sources, autoSelect = reordered, false
		case "SetVPNSourceNodeByID":
			nodeID := stringArg(args, 1, "")
			if len(args) != 2 || !validAndroidFavoriteNodeID(nodeID) {
				return androidSourceError("Неверный идентификатор сервера. Обновите список.")
			}
			found := false
			for _, node := range sources[index].Nodes {
				if androidNodeID(node) == nodeID {
					found = true
					break
				}
			}
			if !found {
				return androidSourceError("Выбранный сервер больше недоступен. Обновите список и выберите сервер снова.")
			}
			sources[index].SelectedNodeID = nodeID
		case "RemoveVPNSource":
			if provider := sources[index].PublicCatalogID; ownedprofile.IsProvider(provider) {
				remaining := make([]androidVPNSource, 0, len(sources))
				for _, source := range sources {
					if !ownedprofile.SameFamily(provider, source.PublicCatalogID) {
						remaining = append(remaining, source)
					}
				}
				sources = remaining
			} else {
				sources = append(sources[:index], sources[index+1:]...)
			}
		case "SetVPNSourceEnabled":
			if len(args) < 2 {
				return androidSourceError("Не указано состояние источника.")
			}
			enabled, ok := args[1].(bool)
			if !ok {
				return androidSourceError("Неверное состояние источника.")
			}
			sources[index].Disabled = !enabled
			if provider := sources[index].PublicCatalogID; ownedprofile.IsProvider(provider) {
				for i := range sources {
					if ownedprofile.SameFamily(provider, sources[i].PublicCatalogID) {
						sources[i].Disabled = !enabled
					}
				}
			}
		case "SetVPNSourceNode", "MoveVPNSource":
			if len(args) < 2 {
				return androidSourceError("Не указан номер элемента.")
			}
			raw, ok := args[1].(float64)
			n := int(raw)
			limit := len(sources)
			if method == "SetVPNSourceNode" {
				limit = len(sources[index].Nodes)
			}
			if !ok || raw != float64(n) || n < 0 || n >= limit {
				return androidSourceError("Элемент списка не найден.")
			}
			if method == "SetVPNSourceNode" {
				sources[index].SelectedNodeID = androidNodeID(sources[index].Nodes[n])
			} else {
				order, ok := ownedprofile.Move(androidSourceInputs(sources), id, n)
				if !ok {
					return androidSourceError("Источник не найден. Обновите список.")
				}
				autoSelect = false
				reordered := make([]androidVPNSource, len(order))
				for i, index := range order {
					reordered[i] = sources[index]
				}
				sources = reordered
			}
		}
	default:
		return androidSourceError("Неизвестная операция с источниками.")
	}

	mu.Lock()
	defer mu.Unlock()
	if revision != current.sourcesRevision || androidSourcesBusyLocked() {
		return androidSourceError("Состояние VPN изменилось. Повторите действие после отключения.")
	}
	previous := captureAndroidSubscriptionStateLocked()
	previousAutoSelect := current.VPNSourceAutoSelect
	oldSources := current.VPNSources
	// Network operations snapshot sources before releasing mu. Merge current
	// display metadata so a rename/star during a download is not overwritten.
	preserveAndroidSourceMetadata(sources, oldSources)
	current.VPNSources = sources
	current.VPNSourceAutoSelect = autoSelect
	syncAndroidSubscriptionLocked()
	clearCachedConfigLocked()
	if err := saveLocked(); err != nil {
		current.VPNSources = oldSources
		current.VPNSourceAutoSelect = previousAutoSelect
		restoreAndroidSubscriptionStateLocked(previous)
		return androidSourceError(androidSubscriptionSaveError)
	}
	current.sourcesRevision++
	emitLocked("vpn-sources-changed", map[string]interface{}{})
	return encode(map[string]interface{}{"success": true})
}

func androidSourceError(message string) string {
	return encode(map[string]interface{}{"success": false, "error": message})
}
