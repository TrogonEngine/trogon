# Process plugins

Run a separate executable as a Trogon service. The game registers one [Process](process.go) with the other core plugins. App startup launches the child and checks its protocol. Calls reuse the same process until shutdown, so the child can keep caches and state between calls.

## In the guide

- [Start with a Go plugin](GUIDE.md#start-with-a-go-plugin)
- [Run the example](GUIDE.md#run-the-example)
- [Wrap a native library](GUIDE.md#wrap-a-native-library)
- [Connect a game](GUIDE.md#connect-a-game)
- [Write the plugin](GUIDE.md#write-the-plugin)
- [Implement another language](GUIDE.md#implement-another-language)
- [Isolate a Go plugin and set a memory ceiling](GUIDE.md#isolate-a-go-plugin-and-set-a-memory-ceiling)
- [Reload one Go worker during play](GUIDE.md#reload-one-go-worker-during-play)
