// Command rift-release makes the key and the signed manifest that let installed apps trust a release.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"rift/internal/protocol"
	"rift/internal/update"
)

const usage = `用法：
  rift-release keygen <私钥文件>                       生成签名密钥，打印公钥
  rift-release manifest --version <版本> --dir <目录>  给目录里的安装包写签名清单，私钥取自 UPDATE_SIGNING_KEY`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 2 && args[0] == "keygen" {
		return keygen(args[1], os.Stdout)
	}
	if len(args) == 0 || args[0] != "manifest" {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("manifest", flag.ExitOnError)
	version := fs.String("version", "", "version of the release")
	dir := fs.String("dir", "", "folder with the release's packages")
	_ = fs.Parse(args[1:])
	trusted, err := update.PublicKey("")
	if err != nil {
		return fmt.Errorf("internal/update/release.pub：%w", err)
	}
	return writeManifest(*dir, *version, os.Getenv("UPDATE_SIGNING_KEY"), trusted)
}

// keygen writes a new private key to file, never over an existing one: apps already installed trust only the old key.
func keygen(file string, out io.Writer) error {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return fmt.Errorf("generate key: %w", err)
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("没能新建私钥文件：%w", err)
	}
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("没能写入私钥文件：%w", err)
	}
	_, err = fmt.Fprintln(out, base64.StdEncoding.EncodeToString(pub))
	return err
}

// packages are the files installed apps update from; a release is not complete without all of them.
func packages(version string) []string {
	return []string{
		update.Asset(protocol.ManagedByScript, "linux", "amd64", version),
		update.Asset(protocol.ManagedByScript, "linux", "arm64", version),
		update.Asset(protocol.ManagedByScript, "darwin", "arm64", version),
		update.Asset(protocol.ManagedByDesktop, "darwin", "arm64", version),
		update.PhoneAsset(version),
	}
}

// others are the rest of a release: what people, the install command and new servers download.
func others(version string) []string {
	return []string{"install.sh", "SHA256SUMS", "rift-server-linux-amd64", "rift-server-linux-arm64", "rift-server-darwin-arm64",
		"rift-" + version + "-macos-arm64.dmg"}
}

// writeManifest signs the packages in dir, provided apps that trust the key trusted would accept the result.
func writeManifest(dir, version, seed string, trusted ed25519.PublicKey) error {
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(seed))
	if err != nil || len(s) != ed25519.SeedSize {
		return errors.New("UPDATE_SIGNING_KEY 没有设置或不是有效的私钥")
	}
	for _, name := range others(version) {
		if _, err := describe(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("附件 %s：%w", name, err)
		}
	}
	m := update.Manifest{Version: version, Files: map[string]update.File{}}
	for _, name := range packages(version) {
		f, err := describe(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("安装包 %s：%w", name, err)
		}
		m.Files[name] = f
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	sig := update.Sign(raw, ed25519.NewKeyFromSeed(s))
	if _, err := update.Parse(raw, sig, trusted); err != nil {
		return fmt.Errorf("客户端不会接受这份清单，检查版本号，以及私钥和 internal/update/release.pub 是否配对：%w", err)
	}
	for name, b := range map[string][]byte{update.ManifestName: raw, update.SignatureName: sig} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
	}
	return nil
}

func describe(path string) (update.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return update.File{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return update.File{}, err
	}
	if n == 0 {
		return update.File{}, errors.New("是空文件")
	}
	return update.File{Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}
