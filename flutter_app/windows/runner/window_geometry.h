#ifndef RUNNER_WINDOW_GEOMETRY_H_
#define RUNNER_WINDOW_GEOMETRY_H_

#include <algorithm>
#include <cstdint>

// Pure geometry helpers are also exercised by compile-time regression tests.
// Positions are signed physical screen coordinates; client sizes are logical
// pixels, so moving between monitors does not change the user's chosen scale.
namespace dropo::window_geometry {

struct Rect {
  int left;
  int top;
  int right;
  int bottom;
};

struct SavedPlacement {
  uint32_t version;
  Rect normal_bounds;
  int client_width;
  int client_height;
};

constexpr uint32_t kPlacementVersion = 2;

// Upgrade the previous compact default once. Later user-resized windows keep
// their chosen dimensions; the native work-area clamp still handles small or
// disconnected monitors and every DPI scale.
constexpr int InitialClientWidth(int saved, uint32_t version) {
  return version < 2 ? std::max(saved, 1200) : saved;
}
constexpr int InitialClientHeight(int saved, uint32_t version) {
  return version < 2 ? std::max(saved, 820) : saved;
}

constexpr int ScaleForDpi(int value, unsigned int dpi) {
  const int64_t scaled = static_cast<int64_t>(value) * dpi;
  return static_cast<int>((scaled + (scaled < 0 ? -48 : 48)) / 96);
}

constexpr int LogicalPixels(int value, unsigned int dpi) {
  return dpi == 0 ? value : static_cast<int>(
      (static_cast<int64_t>(value) * 96 + dpi / 2) / dpi);
}

constexpr bool ValidPlacement(const SavedPlacement& saved) {
  const auto bounds = saved.normal_bounds;
  // Reject corrupt/stale records before passing values to the Win32 APIs.
  // Negative coordinates are expected on monitors left/above the primary one.
  return (saved.version == 1 || saved.version == kPlacementVersion) &&
         saved.client_width >= 120 && saved.client_width <= 16384 &&
         saved.client_height >= 80 && saved.client_height <= 16384 &&
         bounds.left >= -1000000 && bounds.top >= -1000000 &&
         bounds.right <= 1000000 && bounds.bottom <= 1000000 &&
         bounds.right > bounds.left && bounds.bottom > bounds.top;
}

// A single unit is one quarter of the client width and one third of its
// height. Quantizing in physical pixels keeps the ratio exact at every DPI.
struct AspectLimits { int minimum; int maximum; int frame_x; int frame_y; };

constexpr AspectLimits ClientLimits(int work_w, int work_h, int frame_x,
                                    int frame_y, unsigned dpi) {
  const int available = std::min((work_w * 92 / 100 - frame_x) / 4,
                                 (work_h * 92 / 100 - frame_y) / 3);
  const int maximum = std::max(1, std::min(ScaleForDpi(280, dpi), available));
  return {std::min(ScaleForDpi(200, dpi), maximum), maximum, frame_x, frame_y};
}

constexpr Rect ResizeClient(Rect rect, AspectLimits limits, bool use_height,
                            bool left_edge, bool top_edge) {
  const int proposed = use_height ? (rect.bottom - rect.top - limits.frame_y + 1) / 3
                                  : (rect.right - rect.left - limits.frame_x + 2) / 4;
  const int unit = std::clamp(proposed, limits.minimum, limits.maximum);
  const int w = 4 * unit + limits.frame_x, h = 3 * unit + limits.frame_y;
  const int left = left_edge ? rect.right - w : rect.left;
  const int top = top_edge ? rect.bottom - h : rect.top;
  return {left, top, left + w, top + h};
}

constexpr Rect ClampToWorkArea(Rect bounds, Rect work) {
  if (work.right <= work.left || work.bottom <= work.top) {
    return bounds;
  }
  const int width = std::clamp(bounds.right - bounds.left, 1,
                               work.right - work.left);
  const int height = std::clamp(bounds.bottom - bounds.top, 1,
                                work.bottom - work.top);
  const int left = std::clamp(bounds.left, work.left, work.right - width);
  const int top = std::clamp(bounds.top, work.top, work.bottom - height);
  return {left, top, left + width, top + height};
}

}  // namespace dropo::window_geometry

#endif  // RUNNER_WINDOW_GEOMETRY_H_
