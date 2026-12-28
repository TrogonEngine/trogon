// Optional presentation path for browsers where WebGPU renders correctly
// but the compositor cannot display its canvas. Keep the original canvas
// for input. Only this canvas's WebGPU context is adapted.
function copyPresentation(canvas, status) {
  const context = canvas.getContext("webgpu")
  if (!context) throw Error("Copy presentation requires WebGPU.")
  const output = document.createElement("canvas")
  output.setAttribute("aria-hidden", "true")
  output.hidden = true
  output.style.pointerEvents = "none"
  const paint = output.getContext("2d", {alpha: false, willReadFrequently: true})
  if (!paint) throw Error("Unable to create the display canvas.")

  canvas.after(output)
  const opacity = canvas.style.opacity
  let device, buffer, image, generation = 0
  let pending = false, stopped = false
  const configure = context.configure
  const acquire = context.getCurrentTexture
  context.configure = options => {
    const usage = (options.usage ?? GPUTextureUsage.RENDER_ATTACHMENT) | GPUTextureUsage.COPY_SRC
    configure.call(context, {...options, usage})
    generation++
    pending = false
    buffer?.destroy()
    buffer = image = null
    if (device !== options.device) {
      device = options.device
      const active = device
      device.lost.then(() => {
        if (device === active && !stopped) status.textContent = "Graphics device lost. Reload to retry."
      })
    }
  }

  // The browser presents at the end of a rendering task. Enqueue the copy
  // after the frame's synchronous submissions, before the texture expires.
  context.getCurrentTexture = () => {
    const texture = acquire.call(context)
    if (!pending && !stopped) {
      pending = true
      const current = generation
      queueMicrotask(async () => {
        try {
          if (current !== generation || stopped) return
          const {width, height, format} = texture
          if (!["rgba8unorm", "bgra8unorm"].includes(format)) throw Error("Unsupported display format")
          const row = Math.ceil(width / 64) * 256
          if (!image || image.width !== width || image.height !== height) {
            buffer?.destroy()
            image = paint.createImageData(width, height)
            buffer = device.createBuffer({
              size: row * height, usage: GPUBufferUsage.COPY_DST | GPUBufferUsage.MAP_READ
            })
          }
          const dest = buffer
          const encoder = device.createCommandEncoder()
          encoder.copyTextureToBuffer({texture}, {buffer: dest, bytesPerRow: row}, [width, height, 1])
          device.queue.submit([encoder.finish()])
          await dest.mapAsync(GPUMapMode.READ)
          if (current !== generation || stopped) return
          const data = new Uint8Array(dest.getMappedRange())
          const pixels = image.data
          if (row === width * 4) pixels.set(data)
          else for (let y = 0; y < height; y++) {
            pixels.set(data.subarray(y * row, y * row + width * 4), y * width * 4)
          }
          dest.unmap()
          if (format === "bgra8unorm") {
            for (let i = 0; i < pixels.length; i += 4) {
              const blue = pixels[i]
              pixels[i] = pixels[i+2]
              pixels[i+2] = blue
            }
          }
          if (output.width !== width || output.height !== height) {
            output.width = width
            output.height = height
          }
          paint.putImageData(image, 0, 0)
          output.hidden = false
          canvas.style.opacity = "0"
        } catch (error) {
          if (current === generation && !stopped) {
            stop()
            status.textContent = "Display copy failed. " + error.message
          }
        } finally {
          if (current === generation) pending = false
        }
      })
    }
    return texture
  }

  function stop() {
    if (stopped) return
    stopped = true
    generation++
    buffer?.destroy()
    context.configure = configure
    context.getCurrentTexture = acquire
    canvas.style.opacity = opacity
    output.remove()
  }
  return stop
}
