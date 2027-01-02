// Package texcodec encodes and decodes the mobile block-compressed texture
// formats: ETC2 RGB8 and RGBA8, EAC R11 and RG11, and ASTC LDR with 4x4,
// 6x6 and 8x8 blocks (contracts/gfx names them). The BC formats live with
// their users (content/assets/bake/bc, graphics/render/media/bc), which share [DecodeBC7].
//
// The asset bake uses the encoders for mobile targets; the renderer and
// the asset loader use the decoders to expand a texture to RGBA8 for a
// device that cannot sample its format.
//
// Both directions use integer arithmetic only, so a bake gives the same
// bytes on every CPU (rule W9), whatever the number of goroutines.
//
// The ETC2 encoder is a fast mode: for each block it fits the two ETC1
// modes (individual and differential, both flips) from the sub-block
// averages, the planar mode by least squares, and the T and H modes from a
// two-cluster split, and keeps whichever decodes closest. The EAC encoder
// searches every table with the multipliers and bases nearest the block's
// range.
//
// The ASTC encoder writes single-partition, single-plane blocks: endpoints
// on the principal axis of the block's colours (luminance, luminance-alpha,
// RGB or RGBA endpoint modes, direct), refined once by least squares, and
// a choice of weight grids and quantization levels of which it keeps the
// one that decodes closest. Constant blocks become void-extent blocks. The
// ASTC decoder reads the whole LDR profile: up to four partitions, dual
// planes, every LDR endpoint mode and weight grid. HDR endpoint modes,
// HDR void-extent blocks and invalid encodings are errors.
package texcodec
