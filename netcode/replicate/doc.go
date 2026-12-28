// Package replicate runs a world on a server and shows each player the part
// of it that is near.
//
// The server alone simulates. It tells each player's program which entities to
// create, which components changed and what went out of sight, so a world can
// hold far more than one player's connection or processor could take, and a
// changed program learns nothing about what its player should not see. In
// package rollback, by contrast, everyone simulates everything. That needs
// less traffic and hides the delay better in a small match, and it needs a
// simulation that gives the same bits everywhere, which this package does not.
//
// Both sides build the same [Layout]: the components that travel. On the
// server, [Server.Track] says which entities do. Nothing else is ever sent.
//
// # What travels
//
// A component goes to a player whole, when it changed since that player last
// got it, or when the entity was given to that player or taken away. States can
// get lost, and a lost one is not repeated: the next one carries what is
// current by then. When more changed than [ServerConfig].BytesPerSend allows,
// the player's own entities go first, with up to half of it, and then near
// ones. Those left out gain urgency until it is their turn.
//
// With world.parent in the layout, whoever sees an entity also gets its parent,
// even one out of reach, because the place is relative to it. The parent comes
// first and leaves last. What is on an entity that [ServerConfig].Visible hides
// is hidden with it.
//
// The player's commands travel the other way as [netcode.Peer.SendCommand]
// sends them, one a tick, none lost. Count them apart from the ticks: a command
// that SendCommand refuses, because the link was dead for a while, has to leave
// no gap in the numbers. The server takes them with [Client.NextCommand] and has
// to check them: they come from the player's program.
//
// # Movement
//
// A [View] shows world.transform a little late, so that it has a state on
// both sides of the moment it shows and can blend them. What the traffic limit
// holds back for longer than that delay moves in steps. An entity that gets
// another parent, such as someone who enters a vehicle, is put at its newest
// place at once, because its transform is relative to the parent. The
// player's own entity must not wait at all. A [Predictor] moves it at once
// and corrects it when the server's answer comes.
package replicate
