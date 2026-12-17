package platform

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKeepWebKitCompositing(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		disable, forceSHM      string
		wantDisable, wantForce string
	}{
		{"DisabledByWails", "1", "", "0", "1"},
		{"UserChoseNoSHM", "1", "0", "1", "0"},
		{"NotDisabled", "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", tc.disable)
			t.Setenv("WEBKIT_DMABUF_RENDERER_FORCE_SHM", tc.forceSHM)
			KeepWebKitCompositing()
			assert.Equal(t, tc.wantDisable, os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER"))
			assert.Equal(t, tc.wantForce, os.Getenv("WEBKIT_DMABUF_RENDERER_FORCE_SHM"))
		})
	}
}
