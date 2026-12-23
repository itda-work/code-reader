package places

import (
	"io"
	"os"
	"path/filepath"
)

// The last folder is opened by itself at the start. If that ends the app, or the
// screen never comes to rest, every start would end the same way. So the folder
// being opened is written down until the screen has shown it, and a start that
// finds one written down leaves it closed once.

func openingFile(dataDir string) string { return filepath.Join(dataDir, Folder, "opening") }

// Opening writes down that root is being opened.
func Opening(dataDir, root string) error { return write(openingFile(dataDir), []byte(root)) }

// Opened takes back what Opening wrote about root. What was written since then
// about another folder stays.
func Opened(dataDir, root string) {
	if left(dataDir) == root {
		os.Remove(openingFile(dataDir))
	}
}

// LeftOpening gives the folder whose opening did not end, "" for none, and
// forgets it.
func LeftOpening(dataDir string) string {
	root := left(dataDir)
	if root != "" {
		os.Remove(openingFile(dataDir))
	}
	return root
}

func left(dataDir string) string {
	f, err := os.Open(openingFile(dataDir))
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, maxPath))
	return string(b)
}
