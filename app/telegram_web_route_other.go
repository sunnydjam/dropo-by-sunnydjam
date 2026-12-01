//go:build !windows

package main

import "context"

func telegramQuickCheckSystemRoute(string) func(context.Context, string) error { return nil }
