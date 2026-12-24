package studio

// flowCommands are the commands on the way from a new project to a finished
// game. None of them has a key of its own unless the row says so.
func flowCommands() []command {
	return []command{
		{id: "game.build", label: "Build game", group: "File", where: everywhere, run: (*studio).openBuild, off: (*studio).canBuildGame},
	}
}
