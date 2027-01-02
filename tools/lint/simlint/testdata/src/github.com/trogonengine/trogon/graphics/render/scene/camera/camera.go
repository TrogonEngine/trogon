// Package camera is a stand-in for the camera rigs.
package camera

type Follow struct{ Yaw float32 }

func (f *Follow) Update() float32 { return f.Yaw }
