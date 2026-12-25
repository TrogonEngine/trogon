// Package audioscan turns sound into facts an agent can read. An agent cannot
// hear, so a [Scanner] measures levels, silence, onsets and a coarse spectrum
// of plain PCM, one row per simulation tick, and a [Recording] sets those
// measurements beside the sounds a mixer played and the events of the game.
//
// Everything here is measured or estimated from numbers. Nothing recognises
// what a sound is: a name in a report is the name the game gave the clip.
//
// Levels are in dBFS: 0 is full scale and [FloorDB] stands for silence.
package audioscan
