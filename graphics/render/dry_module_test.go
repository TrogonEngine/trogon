package render

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestDryModule(t *testing.T) {
	c := pipelineCache{sampleCoverage: true}
	const common = coverageSwitch + "\n" + lightSwitch
	src := gfx.ShaderProgram{WGSL: common + "\n" + drySwitch}
	for _, tc := range []struct {
		lighting uint8
		samples  uint8
		want     moduleKey
	}{
		{0, 4, msaaModule},
		{1, 4, msaaModule | lightModule},
		{dryLighting, 1, dryModule},
		{dryLighting, 4, msaaModule | dryModule},
	} {
		k := gfx.PipelineKey{Lighting: tc.lighting, SampleCount: tc.samples}
		if got := c.shaderModule(&src, k); got != tc.want {
			t.Errorf("lighting %d, samples %d: got %#x, want %#x", tc.lighting, tc.samples, got, tc.want)
		}
	}
	src.WGSL = common
	k := gfx.PipelineKey{Lighting: dryLighting, SampleCount: 4}
	if got := c.shaderModule(&src, k); got != msaaModule {
		t.Errorf("shader without dry switch: got %#x, want shared module %#x", got, msaaModule)
	}
}
