package main

import "path/filepath"

func gitRealpath(path string) (string, error) { return filepath.EvalSymlinks(path) }
