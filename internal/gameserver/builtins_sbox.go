package gameserver

// s&box (Facepunch) dedicated server. SteamCMD app 1892930, installed
// anonymously (about 10 GB). The Linux server is ./sbox-server and ships its
// own .NET runtime (bin/dotnet). It needs SteamCMD's 64-bit steamclient.so
// in $HOME/.steam/sdk64, which the SteamCMD install puts there (HOME is the
// server folder), and fontconfig for SkiaSharp. +game names the game
// package and, optionally, a map package; there is no +map or +maxplayers
// switch. Checked on this image: it loads facepunch.sandbox with
// facepunch.flatgrass, connects to Steam and uses about 2 GB of RAM idle.
func sboxTemplate() Template {
	return steamServer(Template{
		ID: "ndl-sbox", Name: "s&box", GameTitle: "s&box", Game: "sbox",
		Category: "sandbox", Engine: "source2",
		Summary: "s&box dedicated server from Facepunch. Runs any s&box game package (Sandbox by default) with an optional map package.",
		Startup: "chmod +x ./sbox-server 2>/dev/null; exec ./sbox-server +game {{GAME_PACKAGE}} {{MAP_PACKAGE}} +hostname \"{{SERVER_NAME}}\" " +
			"+port {{SERVER_PORT}} +net_query_port {{QUERY_PORT}}${SBOX_TOKEN:+ +net_game_server_token \"$SBOX_TOKEN\"}",
		Stop: "^C", Done: "Server started!",
		DefaultPorts: []Port{
			{Name: "game", ContainerPort: 27015, Protocol: "udp", Primary: true, Env: "SERVER_PORT"},
			{Name: "query", ContainerPort: 27016, Protocol: "udp", Env: "QUERY_PORT"},
		},
		// SkiaSharp needs fontconfig (it brings freetype and libpng); .NET
		// needs ICU. Without fontconfig the engine fails to bootstrap.
		Dependencies:    []string{"libfontconfig1", "libicu76"},
		DefaultMemoryMB: 4096, MinMemoryMB: 3072, DefaultDiskMB: 20480, DefaultCPUs: 2,
		Tags:    []string{"sandbox", "facepunch", "source2", "steam"},
		Aliases: []string{"sbox", "s&box", "s box", "sandbox"},
		Variables: []Variable{
			envText("Server name", "SERVER_NAME", "Shown to players in the server list.", "No-DAL s&box", true),
			envText("Game package", "GAME_PACKAGE", "The s&box game to run, as org.name from sbox.game (for example facepunch.sandbox).", "facepunch.sandbox", true),
			envText("Map package", "MAP_PACKAGE", "Map loaded with the game, as org.name (for example facepunch.flatgrass). Empty uses the game's default.", "facepunch.flatgrass", false),
			envNumber("Game port", "SERVER_PORT", "Game port (+port).", "27015", true),
			envNumber("Query port", "QUERY_PORT", "Query port for player count and map (+net_query_port).", "27016", true),
			{Name: "Game server token", Env: "SBOX_TOKEN", Description: "Optional Steam game server login token. With it the server keeps one Steam ID across restarts.",
				Viewable: false, Editable: true, Secret: true, FieldType: "password"},
		},
		FriendlyConfig: []Setting{
			{ID: "name", Label: "Server name", Help: "Shown to players in the server list.", Kind: "text", Env: "SERVER_NAME", Restart: true},
			{ID: "game", Label: "Game package", Help: "The s&box game to run (org.name).", Kind: "text", Env: "GAME_PACKAGE", Restart: true},
			{ID: "map", Label: "Map package", Help: "Map loaded with the game (org.name).", Kind: "text", Env: "MAP_PACKAGE", Restart: true},
		},
		ConfigFiles: []ConfigFile{{Path: "users/config.json", Format: "json", Restart: true}},
		SourceRef:   "https://sbox.game/dev/doc/networking/dedicated-servers/",
		DocsURL:     "https://sbox.game/dev/doc/networking/dedicated-servers/",
		Notes: []string{
			"Admins are set in users/config.json: a list of {\"SteamId\": \"7656...\", \"Claims\": [...], \"Name\": \"...\"}.",
			"Players can also join through Steam's relay with the lobby ID from the status console command.",
		},
	}, "1892930", "s&box dedicated server.")
}
