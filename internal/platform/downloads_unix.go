//go:build darwin || linux

package platform

import "github.com/egoist/mygo"

func downloadsDir() string {
	dir, _ := mygo.App.Path(mygo.PathDownloads)
	return dir
}
