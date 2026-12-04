package claude

import "os"

// Home is the user's home folder.
var Home = func() string { h, _ := os.UserHomeDir(); return h }()
