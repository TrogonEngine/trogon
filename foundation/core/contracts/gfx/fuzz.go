package gfx

// ShaderFuzz is the [MaterialDesc.Shader] of hair that is thinner than a
// pixel, such as the down on a face. The renderer draws each hair at least
// about a pixel wide and lets it cover as much less, and leaves hairs out in
// the distance. It needs AlphaBlend, and takes the base colour and the
// roughness. A hair is a strip of triangles whose vertices have
//
//   - as position a point in the middle of the hair,
//   - as normal the skin's normal at the root,
//   - as UV the way from the root (0) to the tip (1), and the radius in
//     metres, positive on one side of the strip and negative on the other,
//   - as tangent the direction of the hair, with a number from 0 to 1 as W:
//     hairs with high numbers are left out first.
const ShaderFuzz = "trogon.fuzz"

// FuzzPixel is the size of a pixel in metres above which [ShaderFuzz] leaves
// hairs out: where it is k times as large, one hair in k is left. A mesh can
// have levels of detail that hold only these.
const FuzzPixel = 0.0004
