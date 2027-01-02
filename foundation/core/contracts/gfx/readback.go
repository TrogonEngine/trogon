package gfx

import "fmt"

// ReadPixels reads a colour texture back as RGBA8 pixels, top row first:
// the one readback helper (blueprint §15.12, "Picking and readback").
// dst must hold Width*Height*4 bytes; format is the texture's format.
//
//   - Row padding: a device copies through a staging buffer whose rows
//     are padded (to 256 bytes on WebGPU); [Device.ReadTexture] removes
//     the padding, so dst is tightly packed.
//   - Channel order: a BGRA texture (the usual swapchain format) is
//     swizzled, so dst is always R, G, B, A.
//   - Y-flip: WebGPU puts the texture origin at the top-left texel and
//     framebuffer y down on every backend (the GL backend flips
//     internally), so the rows come back top-down and none is flipped.
//
// The known-pattern test in plugins/render/wgpu checks all three on every
// backend the machine has. It fails with [ErrUnsupported] for formats
// other than 8-bit RGBA and BGRA.
func ReadPixels(d Device, t TextureID, format TextureFormat, dst []byte) error {
	return readPixels(format, dst, func() error { return d.ReadTexture(t, dst) })
}

// ReadPixelsRegion is [ReadPixels] for the top-left w by h pixels of t,
// read with [Device.ReadTextureRegion]: the part of a bucket-sized render
// target a view drew. dst must hold w*h*4 bytes.
func ReadPixelsRegion(d Device, t TextureID, format TextureFormat, w, h uint32, dst []byte) error {
	return readPixels(format, dst, func() error { return d.ReadTextureRegion(t, w, h, dst) })
}

func readPixels(format TextureFormat, dst []byte, read func() error) error {
	switch format {
	case FormatRGBA8Unorm, FormatRGBA8UnormSRGB:
		return read()
	case FormatBGRA8Unorm, FormatBGRA8UnormSRGB:
		if err := read(); err != nil {
			return err
		}
		SwizzleBGRA(dst)
		return nil
	}
	return fmt.Errorf("%w: ReadPixels of %s; it reads 8-bit RGBA and BGRA", ErrUnsupported, format)
}

// SwizzleBGRA swaps the first and third byte of every 4-byte pixel in p,
// turning BGRA into RGBA and back.
func SwizzleBGRA(p []byte) {
	for i := 0; i+3 < len(p); i += 4 {
		p[i], p[i+2] = p[i+2], p[i]
	}
}
