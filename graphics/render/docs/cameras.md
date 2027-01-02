# Cameras for a game

Package [`graphics/render/scene/camera`](../scene/camera/camera.go) places the camera of a game: behind a character, over a shoulder, in first person or at a fixed spot. For 2D games, `scene2d` has its own [follow camera](#follow-in-2d).

## Follow a character

```go
view := camera.Follow{
	Offset:   mgl32.Vec3{0, 1.6, 0}, // the eyes
	Distance: 4,
	Lag:      .1, // seconds behind a moving character
	Return:   6,  // metres per second, after a wall
	Layers:   physics.AllLayers &^ playerLayer,
}

// In a FixedUpdate system, after physics:
space, _ := physics.SpaceOf(w)
pose := view.Update(space, player.Position, dt)
*transforms.Get(cameraEntity) = pose.Transform()
```

The physics space has no type of its own to declare, so set `Alone` on a system that uses it.

| Camera | Settings |
| --- | --- |
| Behind the character | `Distance` 3 to 6 |
| Over the shoulder | `Distance` 2, `Shoulder` 0.5. A negative value is the left shoulder |
| First person | `Distance` 0 |
| From above | `Distance` 15, `MinPitch` and `MaxPitch` both 1.2 |

Pass the player's input to `view.Turn(right, up)`, in radians. `view.Direction(right, forward)` turns the movement keys or the stick into a direction on the ground as the player sees it.

The camera stops in front of colliders on `Layers`. In a tight corner it can end up inside the character: hide the character while `view.Behind()` is short.

After a teleport call `view.Cut()`, and `Teleport` on the camera's entity, so that neither of them sweeps across the world.

## Fixed cameras and blends

`camera.Look(eye, at)` is a camera at a fixed spot. `camera.Mix(a, b, t)` goes from one camera to another as `t` rises from 0 to 1:

```go
pose := camera.Mix(view.Update(space, player.Position, dt), camera.Look(balcony, statue), t)
```

## Shake

```go
shake := camera.Shake{Move: .08, Turn: .02, Seconds: .6}
shake.Hit(.5) // an explosion far away
pose = shake.Update(pose, dt)
```

`Hit` adds up to 1 at most. Give players a setting for it, because shaking makes some people ill: `Move` and `Turn` at 0 turn it off.

## Follow in 2D

```go
view := scene2d.Follow{
	FreeW: 6, FreeH: 4, // the player moves this far before the camera does
	Lag:    .15,
	Bounds: scene2d.Rect{W: level.Width, H: level.Height},
}
scene.Camera = view.Update(player.X, player.Y, dt, width, height, pixelsPerUnit)
```

## Help with aiming

`AimAssist` slows the turn near a target and pulls it along, for sticks, touch and players with limited movement. Leave it off for a mouse, and give players a setting for it.

```go
assist := camera.AimAssist{Slow: .5, Pull: .8, Layers: walls}
right, up = assist.Turn(space, pose, right, up, moving, dt, []camera.AimTarget{{Position: enemy, Radius: .4}})
view.Turn(right, up)
```

It pulls only while the player turns or moves, and only to targets that no collider on `Layers` hides.

## Signs for places

`MarkOf` tells where on the screen to draw a sign for a goal, a team mate or damage. For a place out of view it gives a spot on the screen's edge and the `Angle` for an arrow there.

```go
m := camera.MarkOf(pose, fovY, float32(width)/float32(height), goal, .06)
x, y := m.X*float32(width), m.Y*float32(height)
```

## Saves and replays

All cameras are plain values. A copy is a save, and the same input gives the same bits on every processor. `Follow` and `Shake` keep where they are in fields of their own, so copy the whole value for a rollback.
