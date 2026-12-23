package main

// Single source of the release version. Release builds override it with
// -ldflags "-X main.version=<v>", so it stays a string variable with a constant initialiser.
var version = "0.6.0"
