import { useEffect, useState } from 'react'
import type { Scene, Viewer } from './trogon'

interface Props {
  /** URL of the viewer build, served from the same origin as the React app. */
  src: string
  scene: Scene
  title?: string
  className?: string
  onReady?: (api: Viewer) => void
  onError?: (error: Error) => void
}

/** The iframe owns one Go runtime. Changing scene updates that runtime in place. */
export function TrogonViewer({src, scene, title='3D scene', className, onReady, onError}: Props) {
  const [api,setApi] = useState<Viewer>()
  const [frame,setFrame] = useState<HTMLIFrameElement|null>(null)
  useEffect(() => {
    if (!frame) return
    const win = frame.contentWindow
    if (!win) return
    function connected() {
      if (win?.trogon) setApi(win.trogon)
    }
    function bind() {
      try {
        win?.addEventListener('trogon-ready',connected)
        connected()
      } catch {
        onError?.(new Error('Serve the viewer from the same origin as the app'))
      }
    }
    frame.addEventListener('load',bind)
    bind()
    return () => {
      frame.removeEventListener('load',bind)
      if (frame.contentDocument) win.removeEventListener('trogon-ready',connected)
      setApi(undefined)
    }
  },[frame,src,onError])
  useEffect(() => {
    if (!api) return
    try { api.render(scene) }
    catch (error) { onError?.(error instanceof Error ? error : new Error(String(error))) }
  },[api,scene,onError])
  useEffect(() => { if (api) onReady?.(api) },[api,onReady])
  return <iframe allow="xr-spatial-tracking" key={src} ref={setFrame} className={className} title={title}
    src={src + (src.includes('?') ? '&' : '?') + 'embed'} style={{border:0,width:'100%',height:'100%'}}/>
}
