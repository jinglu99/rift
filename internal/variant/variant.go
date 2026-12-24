// Package variant names what a build of Rift keeps on a computer, so the test edition runs beside the release one (decision 0156).
package variant

import "fmt"

// Variant is one edition's own names; no two editions share any of them.
type Variant struct {
	// DataDir and FilesDir are folders under home: riftd's own data, and the default place of chats, worktrees and groups.
	DataDir, FilesDir string
	// Label and Unit name the launchd and the systemd service.
	Label, Unit string
	// Title is what the service is called where people see it.
	Title string
}

var (
	release = Variant{DataDir: ".rift", FilesDir: "Rift", Label: "dev.rift.riftd", Unit: "riftd.service", Title: "Rift"}
	test    = Variant{DataDir: ".rift-test", FilesDir: "Rift-test", Label: "dev.rift.riftd.test", Unit: "riftd-test.service", Title: "Rift 测试版"}
)

// Named returns the edition a build was made as: "" for the release one, "test" for the test one.
func Named(name string) (Variant, error) {
	switch name {
	case "":
		return release, nil
	case "test":
		return test, nil
	}
	return Variant{}, fmt.Errorf("未知的 RIFT_APP_VARIANT：%s", name)
}
