package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"centauri3d/internal/updates"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("Bruk: verify-apt-assets <mappe med release-artefakter> <Debian-versjon>")
	}
	dir, version := os.Args[1], os.Args[2]
	for _, arch := range []string{"amd64", "arm64"} {
		if err := verifyAPTAsset(dir, version, arch); err != nil {
			log.Fatalf("Kunne ikke verifisere %s: %v", arch, err)
		}
	}
}

func verifyAPTAsset(dir, version, arch string) error {
	name := fmt.Sprintf("centauri3d_%s_%s.deb", version, arch)
	manifest, err := os.Open(filepath.Join(dir, "release-signed.json"))
	if err != nil {
		return err
	}
	defer manifest.Close()
	deb, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer deb.Close()
	status, err := updates.VerifyServerPackage(manifest, deb, "server_"+arch, "0.0.0")
	if err != nil {
		return err
	}
	if status.Latest.File != name || status.Latest.Version != version {
		return fmt.Errorf("manifestet gjelder en annen pakke eller versjon")
	}
	fmt.Printf("Verifisert signert utgivelse for %s\n", name)
	return nil
}
