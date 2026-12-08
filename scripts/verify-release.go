//go:build ignore

package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type archive struct {
	URL       string
	Size      int64
	Signature string
}

type manifest struct {
	archive
	Version string
	Deltas  []struct {
		archive
		From string
	}
	Previous []struct {
		archive
		Version string
	}
}

var releaseVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func verifyArchive(public ed25519.PublicKey, file string, asset archive, url string) error {
	if asset.URL != url || asset.Size <= 0 {
		return fmt.Errorf("invalid URL or size for %s", file)
	}
	input, err := os.Open(file)
	if err != nil {
		return err
	}
	defer input.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, input)
	if err != nil {
		return err
	}
	signature, err := base64.StdEncoding.DecodeString(asset.Signature)
	if err != nil || size != asset.Size || !ed25519.Verify(public, digest.Sum(nil), signature) {
		return fmt.Errorf("size or signature check failed for %s", file)
	}
	return nil
}

func releaseAssets(configPath, root, target string) ([]string, error) {
	targets := []string{"darwin-arm64", "darwin-amd64", "windows-amd64"}
	switch target {
	case "": // Legacy callers verify all desktop targets.
	case "windows-amd64":
		targets = []string{target}
	default:
		return nil, fmt.Errorf("unsupported release target %q", target)
	}
	var config struct {
		Version string
		Updates struct {
			GitHub, PublicKey string
		}
	}
	if err := readJSON(configPath, &config); err != nil {
		return nil, err
	}
	const destination = "Kongbaiqwe/MyDouyin"
	public, err := base64.StdEncoding.DecodeString(config.Updates.PublicKey)
	if err != nil || len(public) != ed25519.PublicKeySize || config.Updates.GitHub != destination || !releaseVersion.MatchString(config.Version) {
		return nil, fmt.Errorf("invalid fork update configuration")
	}
	version := config.Version
	baseURL := "https://github.com/" + destination + "/releases/download/v"
	assets := []string{destination, "v" + version}
	var manifests []string
	for _, target := range targets {
		dir := filepath.Join(root, target)
		path := filepath.Join(dir, "update-"+target+".json")
		var update manifest
		if err := readJSON(path, &update); err != nil {
			return nil, err
		}
		if update.Version != version || len(update.Deltas) > 1 {
			return nil, fmt.Errorf("unexpected version or delta count in %s", path)
		}
		full := "mydouyin-" + version + "-" + target + ".tar.gz"
		if err := verifyArchive(public, filepath.Join(dir, full), update.archive, baseURL+version+"/"+full); err != nil {
			return nil, err
		}
		assets = append(assets, filepath.Join(dir, full))
		for _, delta := range update.Deltas {
			if !releaseVersion.MatchString(delta.From) || delta.From == version {
				return nil, fmt.Errorf("invalid delta base in %s", path)
			}
			name := "mydouyin-" + delta.From + "-to-" + version + "-" + target + ".delta"
			if err := verifyArchive(public, filepath.Join(dir, name), delta.archive, baseURL+version+"/"+name); err != nil {
				return nil, err
			}
			assets = append(assets, filepath.Join(dir, name))
		}
		for _, previous := range update.Previous {
			name := "mydouyin-" + previous.Version + "-" + target + ".tar.gz"
			if !releaseVersion.MatchString(previous.Version) || previous.Version == version || previous.URL != baseURL+previous.Version+"/"+name {
				return nil, fmt.Errorf("invalid historical archive URL in %s", path)
			}
		}
		_, arch, _ := strings.Cut(target, "-")
		installer := "mydouyin-" + version + "-" + arch + ".dmg"
		if target == "windows-amd64" {
			installer = "mydouyin-setup-" + version + "-amd64.exe"
		}
		installerPath := filepath.Join(dir, installer)
		if info, err := os.Stat(installerPath); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("missing installer %s", installerPath)
		}
		assets = append(assets, installerPath)
		manifests = append(manifests, path)
	}
	return append(assets, manifests...), nil
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "Usage: verify-release CONFIG RELEASE_DIR")
		os.Exit(2)
	}
	assets, err := releaseAssets(os.Args[1], os.Args[2], os.Getenv("MYDOUYIN_RELEASE_TARGET"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, asset := range assets {
		fmt.Println(filepath.ToSlash(asset))
	}
}
