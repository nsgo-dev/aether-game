package toonchar

import (
	"testing"

	"github.com/nsgo-dev/nsgo/gpu"
)

// NSGo refuses some WGSL, such as operators that need parentheses, only when a shader is created, so every variant is created here.
func TestEveryShaderVariantCompiles(t *testing.T) {
	sources := map[string]string{
		"SkinnedToonWGSL":        SkinnedToonWGSL,
		"SkinnedToonOutlineWGSL": SkinnedToonOutlineWGSL,
		"palette outline":        outlineStart + paletteSlot + outlineEnd,
	}
	for name, format := range map[string]gpu.TextureFormat{"unorm": gpu.FormatRGBA8Unorm, "linear": gpu.FormatRGBA16Float} {
		sources["palette toon "+name] = filmicWGSL(format) + toonStart + paletteSlot + toonEnd
		sources["environment "+name] = filmicWGSL(format) + envWGSL
	}
	for name, src := range sources {
		if _, err := gpu.CompileWGSL(src); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := gpu.CompileWGSL("@fragment\nfn f(@location(0) x: f32) -> @location(0) vec4<f32> { let b = x > 0.0 && x < 1.0 || x > 2.0; return vec4<f32>(select(0.0, 1.0, b)); }"); err == nil {
		t.Error("CompileWGSL accepts operators that need parentheses, so this test proves nothing")
	}
}
