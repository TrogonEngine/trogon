// The fuel field moves with the gas. Below ignition temperature it stays
// unburned, so cooling or a diverted pilot can stop a flame. Integrate the
// local first-order reaction over the step with a fixed ignition factor.
// Return remaining fuel, heat and suspended soot, respectively.
fn smoke_burn(fuel: f32, heat: f32, density: f32, dt: f32) -> vec3<f32> {
    let ignition = smoothstep(0.12, 0.45, heat);
    let consumed = fuel * (1.0 - exp(-dt * 5.0 * ignition));
    return vec3<f32>(min(12.0, fuel - consumed), heat + 1.8 * consumed, density + 0.32 * consumed);
}
