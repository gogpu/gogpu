//go:build android

package native

import (
	"github.com/gogpu/gogpu/gpu/types"
	"github.com/gogpu/gputypes"
)

// BackendInfo returns the backend display name and mask. Android answers
// Vulkan for every graphics API, since wgpu registers only Vulkan there: its
// Android scope rejects GLES and the software fallback.
func BackendInfo(_ types.GraphicsAPI) (name string, mask gputypes.Backends) {
	return "Pure Go (Vulkan)", gputypes.BackendsVulkan
}
