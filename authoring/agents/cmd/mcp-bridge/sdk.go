package main

import "strings"

// These are source entry points, never operations granted by the host.
// Keep the package and symbol separate so clients can look up the exact
// signature from the checkout with go doc.
type recipe struct {
	Feature string `json:"feature"`
	Package string `json:"package"`
	Symbol  string `json:"symbol"`
	Build   string `json:"build"`
}

// Clients may see only initialize until they decide whether to use a
// server. Generate the menu from the same entries returned by search.
func sdkMenu() string {
	titles := make([]string, len(sdk))
	for i, r := range sdk {
		titles[i] = r.Feature
	}
	return "\nGo SDK topics (source changes)\n" + strings.Join(titles, " · ")
}

func (r recipe) lookup() string {
	path := "github.com/trogonengine/trogon/" + r.Package
	if r.Symbol != "" {
		path += "." + r.Symbol
	}
	return "go doc " + path
}

var sdk = []recipe{
	{"New game starter project and playable prototype", "foundation/core", "App", "From the SDK checkout run go run ./cmd/newgame -module example.com/mygame ../mygame inside trogon. It generates a level, game rules, a window and a play test."},
	{"Desktop release, package and export", "cmd/window", "", "For playable games run python3 packaging/desktop.py build cmd/window demo.zip --name demo --target linux-amd64 --profile release inside trogon. See packaging/README.md for Windows and macOS."},
	{"God rays, sun shafts and volumetric fog", "foundation/core/contracts/weather", "VolumetricFog", "Set Environment.Fog.Density above zero, enable Sun.Shadows and set Fog.SunShafts to linear RGB. SunShaftDistance controls reach. See harbor/game/daylight.go."},
	{"Sun, weather and day night timelapse", "graphics/render/lighting/environment", "Illuminate", "Pass a frame packet, local hour and clearing fraction. Weather.Apply also sets cloud cover, mist and exposure for a preset."},
	{"Ocean, water reflections and waves", "graphics/render", "Ocean", "Create once with Renderer.NewOcean. Append an OceanFrame with Seconds, Bed, Waterline and Wakes. Sample HeightAt after Append. Close on teardown."},
	{"Boats, floating bodies and buoyancy", "simulation/physics/marine", "Waterplane", "Use Pose with Ocean.HeightAt for pitch and roll. Catenary samples hanging ropes by arc length. See harbor/game/skiff.go."},
	{"Cloth, sails and wind", "simulation/physics/cloth", "Solver", "Pin sail edges and advance the constrained mesh on fixed ticks. Bind the solved points to skinning joints. See harbor/game/cloth.go."},
	{"Trees, foliage and wind animation", "foundation/core/contracts/gfx", "WindBend", "Set MaterialDesc.Wind, animate Environment.Wind.Seconds and supply wind velocity. Keep trunk roots fixed. See harbor/game/wind.go."},
	{"Lights, shadows and lamps", "foundation/core/contracts/gfx", "Light", "Append point, spot or rectangular lights to FramePacket.Lights. Pair a fixture with an emissive surface. Set Shadows on the lights that need occlusion."},
	{"Dynamic GI and indirect lighting", "graphics/render", "GIConfig", "Enable Config.DynamicGI and budget probe updates. Supply simplified FramePacket.GIProxies or enable AutoProxies."},
	{"Physically based materials and textures", "foundation/core/contracts/gfx", "MaterialDesc", "Set Params, Textures and an optional Surface graph. Use Renderer.CreateMaterial and assign the returned ID to instances."},
	{"Post processing, bloom and color grading", "graphics/render", "PostProcess", "Call Renderer.SetPostProcess to tune contrast, saturation and sharpening. FramePacket.Environment controls bloom and exposure."},
	{"Rain, wet streets and puddles", "graphics/render", "RainField", "Set Environment.Climate and append seeded drops with a surface height callback. See harbor/game/scene.go."},
	{"Procedural mesh, pipes and ropes", "graphics/render/scene/surfaces", "Tube", "Build a path in metres, set Radius and Sides and call AppendTo with mesh data before upload."},
	{"2D sprites and lighting", "graphics/render/scene/scene2d", "Scene", "Prepare a camera and sprite list for the 2D pass. See graphics/render/scene/scene2d for lighting and grading options."},
	{"Particles, smoke and VFX", "graphics/effects", "System", "Drive emitters from the simulation clock. Use a seeded effect for deterministic replay."},
	{"2D and 3D physics and collisions", "simulation/physics", "Plugin", "Register physics with the app. Use simulation/physics/flat for 2D and simulation/physics/rigid for 3D bodies."},
	{"Terrain, roads and procedural worlds", "environment/worlds", "Terrain", "Start from a seeded Config. Use environment/worlds/terrain for streaming and painting ground around a moving focus."},
	{"Procedural placement and scatter", "environment/procedural", "Graph", "Build a seeded field graph. Evaluate placements by cell and rebuild regions affected by edits."},
	{"Navigation, pathfinding and crowds", "simulation/navigation", "Mesh", "Use MeshQuery for navigation mesh paths or Grid for cells. Add links for doors and disconnected rooms."},
	{"Enemy AI, behaviour trees, sight and hearing", "simulation/ai/behave", "Spec", "Write a tree in Go or JSON and compile it with a Library of actions. Add simulation/ai/act for walking and simulation/ai/sense for sight and hearing. See examples/guard."},
	{"Skeletal animation, motion blending and IK", "actors/animation", "Rig", "Bind tracks to a rig. Use layers for blending and foot placement for grounding. See actors/animation/retarget for transferring motion."},
	{"Crowds of animated characters on the GPU", "actors/posegraph", "Playback", "Compile one animation graph for a shared rig. Advance each actor in the simulation and call Apply before other palettes. See actors/posegraph/README.md."},
	{"Characters, face and dialogue", "actors/characters", "Performance", "Combine speech, blinks and gaze with the character rig. See actors/characters/presence for runtime behaviour."},
	{"Input, game loop and plugins", "foundation/core", "App", "Register plugins with core.NewApp, bind input and run simulation on fixed ticks. See harbor/game/run.go."},
	{"Gameplay graphs and triggers", "foundation/core/gameplay", "Graph", "Define nodes and channels and step the graph with simulation ticks. See harbor/game/groups.go."},
	{"Game UI, HUD and menus", "authoring/editor/gameui", "UI", "Show .screen files over a game and send it the input events. Design the screens in Studio. See authoring/editor/docs/screens.md."},
	{"Spatial audio, sound and music", "audio/audio3d", "Renderer", "Position voices relative to the listener. Use audio/audio3d/binaural for headphones and mixer for output."},
	{"Assets, loading and hot reload", "content/assets", "Registry", "Resolve stable asset IDs from a source. Use a Watcher during development and PakSource for packaged assets."},
	{"Let an AI agent play the game, and save its run as a test", "authoring/agents/attach", "Config", "Set an agent.Playable resource and add the plugin of attach.New in a build with -tags agentapi. Runs saved by play.save play again with authoring/agents/plays. See authoring/agents/GUIDE.md."},
	{"Testing, replay and regression", "testing/playtest", "Bundle", "Record inputs and a reproducible scenario. Run it headless and compare the first divergent tick."},
	{"Player camera: third person, first person, shoulder, shake", "graphics/render/scene/camera", "Follow", "Follow a character, stop at walls and blend between cameras. See graphics/render/docs/cameras.md. Use scene2d.Follow in 2D."},
	{"Touch screen, fingers, pinch and on-screen controls", "graphics/render/touchpad", "Pad", "Put a controller on a touch screen. Read single fingers with core.InputSnapshot.Touches. See foundation/core/GUIDE.md."},
	{"Loading screen and progress bar", "graphics/render/loading", "Plugin", "Hold the game until files, shaders and light probes are ready. See graphics/render/docs/loading-screen.md."},
	{"Camera tracks and cinematic sequences", "graphics/render/media/film", "Sequence", "Use tracks and time keys to prepare a shot. See graphics/render/lighting/environment for interpolating camera positions and rotations."},
	{"Project decals, dirt and surface wear", "foundation/core/contracts/gfx", "Decal", "Place a decal volume over receiving geometry. Use SceneDecal for the authored scene component."},
	{"Texture streaming and residency", "graphics/render/resources/virtualtexture", "Cache", "Configure the virtual texture cache, budget resident pages and inspect cache statistics."},
	{"Geometry streaming and LOD", "graphics/render/resources/geometrypages", "Stream", "Build an archive of geometry pages and stream the hierarchy within a memory budget."},
	{"2D physics, platformers and triggers", "simulation/physics/flat", "Space", "Create a flat space for colliders, characters and joints. Process contact events on the simulation tick."},
	{"Vehicles, cars and suspension", "simulation/physics/rigid", "Vehicle", "Combine a chassis body with wheels, controls and wheel contacts. See simulation/physics/rigid for anti-roll support."},
	{"Multiplayer lobby, matchmaking and game discovery", "network/netcode/services/lobby", "Queue", "Group players and assemble a roster. Use network/netcode/services/directory for server listings. See docs/guides/multiplayer.md."},
	{"Server-owned world, replication and client prediction", "network/netcode/replicate", "Server", "Track entities on the server and show each player what is near with a View. Move the player's own entity with a Predictor. See docs/guides/multiplayer.md."},
	{"Multiplayer in a browser over WebSocket", "network/netcode/transport/websocket", "Server", "Put a Server before the UDP transport and Dial it from the player's page. See docs/guides/multiplayer.md."},
	{"Voice chat, microphone speech and push to talk", "network/netcode/services/voice", "Encoder", "Encode recorded speech and send it with netcode.Peer.SendVoice. Play each other player with a Talker as an audio stream. See docs/guides/multiplayer.md."},
	{"Dedicated server for a shared world, with saves", "network/netcode/server", "RunWorld", "Run a server that owns its world. It handles players, voices, saves and the directory. See docs/guides/multiplayer.md."},
	{"Networking, dedicated servers and saves", "network/netcode/server", "Config", "Use the dedicated server configuration for a hosted match. See network/netcode/server/README.md for persistence."},
	{"Scripts, scheduling and gameplay logic", "foundation/core/script", "Scheduler", "Use a scheduler with a script driver to run gameplay logic in a fixed simulation step."},
	{"Diagnostics, frame times and performance", "foundation/diagnostics", "Plugin", "Register diagnostics with the app and use HitchReport to investigate long frames."},
	{"Localization and translated strings", "presentation/text", "Catalog", "Use the text catalog for localized messages. See presentation/text/README.md for language selection."},
	{"Music mixing and sound output", "audio/mixer", "Mixer", "Mix audio streams and route them to an output. Inspect OutputStats for device feedback."},
	{"Check sound against gameplay without hearing it", "audio/mixer", "Recorder", "Give the game a Recorder as its audio.Output, call Event for what should be heard and EndTick after each tick, then read Recording().Report. Serve it to agents as audio.listen with headless.Options.ListenScenario."},
	{"Live plugins and reload", "content/plugin", "Live", "Manage plugin processes through a live instance. See the plugin package for its configuration and status."},
}
