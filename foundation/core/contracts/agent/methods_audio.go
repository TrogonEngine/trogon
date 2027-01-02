package agent

// Sound as facts, for agents that cannot hear.
const (
	// MethodAudioListen runs a scenario without a sound device and reports
	// what was audible in it.
	MethodAudioListen = "audio.listen"
	// MethodAudioClip measures one sound file of the project.
	MethodAudioClip = "audio.clip"
)

// audioMethods are the methods this file adds; [Methods] lists them.
func audioMethods() []MethodInfo {
	return []MethodInfo{
		{MethodAudioListen, AccessRead, false, "Run one scenario (saved name or inline) with its sound rendered offline, and report by tick: which game events made a sound, how late and whether it was heard, masked, too quiet or missing; every voice; and the level, onsets and spectrum of the mix. from, to, rows and buckets narrow it."},
		{MethodAudioClip, AccessFiles, false, "Measure a WAV or Ogg Vorbis file of the asset root: length, loudness, silence, clipping, onsets, spectrum, and tempo when it is regular. It measures sound and does not recognise it."},
	}
}
