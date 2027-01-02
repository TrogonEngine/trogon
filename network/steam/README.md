# Steam

Import `github.com/trogonengine/trogon/network/steam` to connect a game to Steam. The package is optional. A game that does not import it has no Steam code, and a game that does still runs without Steam.

**This package has not been tested against Steam.** Its tests use a small stand-in for the library, and the functions, structs and version names were compared with the headers of Steamworks SDK 1.64. Go through [the test by hand](GUIDE.md#test-with-steam) with your own app before you release.

It works on Linux and Windows on x86-64. On Windows it has only been compiled. On other systems `Open` returns `steam.ErrUnavailable`.

## In the guide

- [Start](GUIDE.md#start)
- [What there is](GUIDE.md#what-there-is)
- [Release](GUIDE.md#release)
- [Test](GUIDE.md#test)
