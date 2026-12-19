//go:build !(darwin || linux || freebsd || netbsd || openbsd)

package store

import (
	"io"
	"os"
)

const platformSupportsSHMMmap = false

func openReadOnlyFD(string) int {
	return -1
}

func closeReadOnlyFD(int) {}

func fstatStamp(int) (uint64, int64, int64, bool) {
	return 0, 0, 0, false
}

func statPathStamp(path string) (uint64, int64, int64, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, 0, false
	}
	return 0, info.Size(), info.ModTime().UnixNano(), true
}

func preadReadOnlyFD(int, []byte, int64) (int, error) {
	return 0, io.EOF
}

func mmapReadOnlySHM(int, int64) []byte {
	return nil
}

func munmapReadOnlySHM([]byte) {}
