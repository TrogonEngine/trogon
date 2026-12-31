export type ShaderGraph = {nodes:Array<{op:string,value?:number,inputs?:number[]}>,outputs:Record<string,number>}
declare const shaderNode: unique symbol
export type ShaderValue = number | {readonly [shaderNode]: true}
export type MaterialMap = 'base'|'metalRough'|'normal'|'emissive'|'occlusion'|'clearcoat'|'coatRoughness'|'coatNormal'|'transmission'|'thickness'|'iridescence'|'filmThickness'|'sheenColor'|'sheenRoughness'|'anisotropy'|'specular'|'specularColor'
export type TextureSlot = number | MaterialMap
export type StudyTexture = ({
  /** Embedded PNG or JPEG data URI. */
  src:string
} | {
  /** Base64 RGBA8 pixels, top to bottom. */
  rgba:string
  width:number
  height:number
}) & {
  space?:'linear'|'srgb'
  filter?:'nearest'|'linear'|'trilinear'
  wrapS?:'clamp'|'repeat'|'mirror'
  wrapT?:'clamp'|'repeat'|'mirror'
  scale?:[number,number]
  offset?:[number,number]
  rotation?:number
}
export type ShaderBuilder = {
  /** Dot the point with each of three matrix rows. */
  transform3(point:ShaderValue, x:ShaderValue, y:ShaderValue, z:ShaderValue): ShaderValue
  repeat<T>(count:number, value:T, step:(value:T,index:number)=>T): T
  /** Omit lod for automatic mip selection. */
  texture(slot:TextureSlot, uv:ShaderValue, lod?:ShaderValue): ShaderValue
  textureGrad(slot:TextureSlot, uv:ShaderValue, dx:ShaderValue, dy:ShaderValue): ShaderValue
  textureSize(slot:TextureSlot, lod?:ShaderValue): ShaderValue
  texelFetch(slot:TextureSlot, xy:ShaderValue, lod?:ShaderValue): ShaderValue
  parameter(value:number): ShaderValue
  uniform(slot:number): ShaderValue
} & {
  [op in 'time'|'uv'|'uv1'|'world'|'normal'|'geometric'|'view'|'vertex'|'base_color'|'emissive'|'facing'|'slope'|'u'|'v'|'world_x'|'world_y'|'world_z'|'surface_x'|'surface_y'|'surface_z'|'base_r'|'base_g'|'base_b'|'vertex_r'|'vertex_g'|'vertex_b'|'ao'|'normal_x'|'normal_y'|'height'|'metallic_map'|'roughness_map']:
    ()=>ShaderValue
} & {
  [op in 'x'|'y'|'z'|'w'|'xy'|'yz'|'xz'|'xyz'|'normalize'|'length'|'noise2d'|'invert'|'square'|'sin'|'cos'|'abs'|'fract'|'smoothstep'|'sign'|'floor'|'ceil'|'sqrt'|'log'|'exp'|'saturate']:
    (a:ShaderValue)=>ShaderValue
} & {
  [op in 'vec2'|'rotate2d'|'dot'|'cross'|'reflect'|'distance'|'noise'|'multiply'|'add'|'subtract'|'divide'|'power'|'step'|'min'|'max'|'mod'|'atan2']:
    (a:ShaderValue,b:ShaderValue)=>ShaderValue
} & {
  [op in 'vec3'|'mix'|'height_mix'|'smoothstep_range'|'clamp']:
    (a:ShaderValue,b:ShaderValue,c:ShaderValue)=>ShaderValue
} & {
  [op in 'vec4']:
    (a:ShaderValue,b:ShaderValue,c:ShaderValue,d:ShaderValue)=>ShaderValue
}
export interface VertexOptions {
  margin?:number
  texture?:{width:number,height:number,rgba:string}
}
export interface VertexGraph extends VertexOptions {
  direct?: boolean
  normal?: number
  nodes: ShaderGraph['nodes']
  targets: Array<{offset:number,weight:number}>
}
type VertexOp =
  'transform3'|'repeat'|'rotate2d'|'distance'|'reflect'|'floor'|'ceil'|'sign'|'log'|'exp'|'step'|'power'|'mod'|'atan2'|'smoothstep_range'|
  'parameter'|'uniform'|'time'|'uv'|'u'|'v'|'normal'|'x'|'y'|'z'|'w'|'xy'|'yz'|'xz'|'xyz'|
  'vec2'|'vec3'|'vec4'|'length'|'normalize'|'dot'|'cross'|'add'|'subtract'|'multiply'|'divide'|
  'sin'|'cos'|'square'|'abs'|'fract'|'invert'|'min'|'max'|'mix'|'clamp'|'saturate'|'smoothstep'|'sqrt'
export type VertexBuilder = { [K in VertexOp]: ShaderBuilder[K] } & {position(): ShaderValue, texture(uv:ShaderValue):ShaderValue}
export type VertexTargets = Array<{offset:ShaderValue,weight:ShaderValue}>
export type Vec4 = [number,number,number,number]
export type Vec3 = [number,number,number]
export type Example = 'radio'|'vases'|'knot'|'columns'|'grid'|'robot'|'finishes'|'monitor'|'aurora'
export interface Surface {
  specularStrength?: number
  specularColor?: Vec3
  filmThicknessMin?: number
  clearcoat?: number
  coatRoughness?: number
  transmission?: number
  ior?: number
  thickness?: number
  dispersion?: number
  absorption?: Vec3
  iridescence?: number
  filmIOR?: number
  filmThickness?: number
  anisotropy?: number
  anisotropyRotation?: number
  sheenTint?: Vec3
  sheenRoughness?: number
}
export type Primitive = 'points'|'lines'|'lineLoop'|'lineStrip'|'triangles'
export interface Mesh {
  kind: 'text'|'plane'|'box'|'sphere'|'cylinder'|'torus'|'cone'|Primitive
  text?:string
  depth?:number
  bold?:boolean
  positions?: Vec3[]
  colors?: (`#${string}`)[]
  indices?: number[]
  lineWidth?: number
  pointSize?: number
  pickLayers?: number
  name?: string
  color?: `#${string}`
  position?: Vec3
  rotation?: Vec3
  quaternion?: Vec4
  scale?: Vec3
  metallic?: number
  roughness?: number
  surface?: Surface
  unlit?: boolean
  graph?: ShaderGraph
  vertexGraph?: VertexGraph
  doubleSided?: boolean
  maps?: Partial<Record<MaterialMap,number>>
}
export interface Scene {
  name?: string
  meshes: Mesh[]
  textures?: StudyTexture[]
  uniforms?: Vec4[]
  shaderTime?: number
  shaderPaused?: boolean
  bloom?: number
  occlusion?: number
  reflections?: number
  fogDensity?: number
  focusDistance?: number
  defocusPixels?: number
  motionBlur?: number
  vignette?: number
}
export interface PickOptions {
  /** World distances along the ray. A far distance of zero is unbounded. */
  near?: number
  far?: number
  /** Unsigned bit mask. Zero selects all meshes. */
  layers?: number
  /** Positive radii in world units override pixel sizes. */
  pointThreshold?: number
  lineThreshold?: number
  /** Returns up to 1024 hits by default. Maximum 4096. */
  limit?: number
}
export interface Pick {
  name: string
  distance: number
  point: Vec3
  normal: Vec3
  primitive: Primitive
  face: number
  uv: [number,number]
  uv1: [number,number]|null
  indices: [number,number,number]
  barycentric: Vec3
  distanceToRay: number
}
export interface Stats {
  Frames: number
  Draws: number
  Instances: number
  Triangles: number
  Lines: number
  Points: number
  ShadowDraws: number
  Culled: number
  UploadBytes: number
}
export type ImmersiveMode = 'immersive-vr'|'immersive-ar'
export type AnchorState = 'none'|'creating'|'tracking'|'lost'|'restoring'|'failed'
export interface ImmersiveOptions {
  /** Fitted model diagonal in metres. Set 0 for world coordinates in metres. */
  size?: number
  framebufferScaleFactor?: number
  referenceSpace?: 'local'|'local-floor'|'bounded-floor'|'unbounded'
  pointers?: boolean
  /** Show the tracked joint skeleton. Enabled in VR by default. */
  hands?: boolean
  /** Request optional per-eye real-world occlusion in AR. */
  depthSensing?: boolean
  /** Track fitted AR placements when supported. Saving is always explicit. */
  anchors?: boolean
}
// Structural types keep the wrapper usable without installing @types/webxr.
export interface TrackedSource {
  readonly handedness: 'none'|'left'|'right'
  readonly targetRayMode: string
  readonly targetRaySpace: EventTarget
  readonly gripSpace?: EventTarget|null
  readonly profiles: readonly string[]
  readonly gamepad?: Gamepad|null
  readonly hand?: ReadonlyMap<string,EventTarget>|null
}
export interface ImmersiveSession extends EventTarget {
  readonly visibilityState: string
  readonly environmentBlendMode: string
  readonly inputSources: ArrayLike<TrackedSource>
  end(): Promise<void>
}
export interface TrackedPose {
  readonly transform: {readonly matrix: Float32Array}
}
export interface TrackingFrame {
  readonly session: ImmersiveSession
  getPose(space: EventTarget, relativeTo: EventTarget): TrackedPose|null
  getJointPose?(joint: EventTarget, relativeTo: EventTarget): (TrackedPose & {radius:number})|null
}
export interface ImmersiveLayer {
  readonly framebuffer: WebGLFramebuffer|null
  readonly framebufferWidth: number
  readonly framebufferHeight: number
}
export interface ImmersiveEvents {
  statechange: 'idle'|'starting'|'presenting'|'ending'
  placement: {placed:boolean,surface:boolean}
  anchorchange: {state:AnchorState,handle:string|null}
  error: Error
  frame: {frame:TrackingFrame,time:number,space:EventTarget,layer:ImmersiveLayer,
    pose:TrackedPose & {views:readonly (TrackedPose & {eye:string,projectionMatrix:Float32Array})[]}}
  input: {type:'selectstart'|'selectend'|'select'|'squeezestart'|'squeezeend'|'squeeze',
    source:TrackedSource,frame:TrackingFrame,ray?:Float32Array,grip?:Float32Array|null,hit:Pick|null}
}
export interface ImmersiveViewer {
  readonly state: ImmersiveEvents['statechange']
  readonly mode: ImmersiveMode|null
  readonly session: ImmersiveSession|null
  readonly referenceSpace: EventTarget|null
  readonly layer: ImmersiveLayer|null
  readonly placed: boolean
  readonly depthSensing: boolean
  readonly anchorState: AnchorState
  readonly anchorHandle: string|null
  readonly canSaveAnchor: boolean
  readonly persistentAnchors: readonly string[]
  saveAnchor(): Promise<string>
  restoreAnchor(handle: string): Promise<void>
  deleteAnchor(handle: string): Promise<void>
  supported(mode: ImmersiveMode): Promise<boolean>
  start(mode: ImmersiveMode, options?: ImmersiveOptions): Promise<ImmersiveSession>
  recenter(): void
  end(): Promise<void>
  addEventListener<K extends keyof ImmersiveEvents>(type:K, fn:(event:CustomEvent<ImmersiveEvents[K]>)=>void, options?:AddEventListenerOptions|boolean):void
  removeEventListener<K extends keyof ImmersiveEvents>(type:K, fn:(event:CustomEvent<ImmersiveEvents[K]>)=>void, options?:EventListenerOptions|boolean):void
}
export interface Compute {
  write(slot:number,data:ArrayBufferView,offset?:number):void
  dispatch(x:number,y?:number,z?:number):void
  read(slot:number,offset?:number,size?:number):Promise<ArrayBuffer>
  close():void
}
export interface Viewer {
  createCompute(wgsl:string,bindings:Array<{size:number,readOnly?:boolean}>):Promise<Compute>
  readonly xr: ImmersiveViewer
  vertexGraph(build:(g:VertexBuilder)=>VertexTargets|{targets:VertexTargets,normal?:ShaderValue},options?:VertexOptions): VertexGraph
  graph(build:(g:ShaderBuilder)=>Record<string,ShaderValue>): ShaderGraph
  image(file: Blob): Promise<{src:string}>
  render(scene: Scene): void
  /** Set a zero-based uniform slot (0 through 15), or read its current value. */
  uniform(slot: number, value?: Vec4): Vec4
  layer(clip:number, weight:number, additive?:boolean): void
  /** Passing a time pauses the clock unless paused is false. */
  shaderTime(seconds?: number, paused?: boolean): {seconds:number, paused:boolean}
  load(url: string, options?: {materialPurpose?: string}): void
  export(format?: 'scene'|'glb'|'gltf'|'usda'|'usd'|'usdz'|'obj'|'ply'|'stl'|'pose'|'motionGLB'|'motionGLTF'): Uint8Array
  cancel(): void
  example(id: Example): void
  variants(): string[]
  /** 0 restores the original materials. Model variants start at 1. */
  variant(index:number): void
  cameras(): string[]
  /** 0 restores orbit. Embedded cameras start at 1. */
  camera(index:number): void
  orbit(yaw: number,pitch: number): void
  reset(): void
  pick(x: number,y: number,options?: PickOptions): Pick|null
  pickAll(x: number,y: number,options?: PickOptions): Pick[]
  raycast(origin: Vec3,direction: Vec3,options?: PickOptions): Pick[]
  stats(): Stats
}
declare global {
  interface Window {
    trogon?: Viewer
    TrogonXR: new (canvas:HTMLCanvasElement,overlay?:HTMLElement|null)=>ImmersiveViewer
  }
  interface WindowEventMap { 'trogon-ready': Event }
}
