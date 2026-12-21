package backup

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/i18n"
)

// WalkFiles visits every regular file in a backup archive without extracting
// it to disk. The archive must contain a valid manifest and safe entry names.
// The reader passed to fn is only valid for the duration of the call. Returning
// an error from fn stops the walk.
func WalkFiles(file string, identities []age.Identity, fn func(rel string, modTime time.Time, r io.Reader) error) (retErr error) {
	_, _, tr, closeFn, err := openTar(file, identities)
	if err != nil {
		return err
	}
	defer func() {
		if err := closeFn(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf(i18n.T("restore: close archive: %w", "restore: fechar arquivo: %w"), err))
		}
	}()

	foundManifest := false
	seen := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf(i18n.T("restore: read %s: %w", "restore: ler %s: %w"), file, err)
		}
		if hdr.Name == ManifestName {
			if hdr.Typeflag != tar.TypeReg || hdr.Size > 1<<20 {
				return errors.New(i18n.T("restore: invalid manifest", "restore: manifesto inválido"))
			}
			var manifest Manifest
			if err := json.NewDecoder(io.LimitReader(tr, 1<<20)).Decode(&manifest); err != nil {
				return fmt.Errorf(i18n.T("restore: manifest: %w", "restore: manifesto: %w"), err)
			}
			if manifest.Format != Format && manifest.Format != FormatV1 {
				return fmt.Errorf(i18n.T("restore: unsupported format %q (supported: %q, %q)", "restore: formato não suportado %q (suportados: %q, %q)"), manifest.Format, FormatV1, Format)
			}
			foundManifest = true
			continue
		}
		rel, err := cleanArchiveName(hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir, tar.TypeReg:
		case tar.TypeSymlink:
			if err := validateLink(rel, hdr.Linkname); err != nil {
				return err
			}
		default:
			return fmt.Errorf(i18n.T("restore: unsupported entry type in %q", "restore: tipo de entrada não suportado em %q"), hdr.Name)
		}
		if hdr.Typeflag != tar.TypeDir {
			if seen[rel] {
				return fmt.Errorf(i18n.T("restore: duplicate entry %q", "restore: entrada duplicada %q"), rel)
			}
			seen[rel] = true
		}
		if hdr.Typeflag == tar.TypeReg {
			if err := fn(rel, hdr.ModTime, tr); err != nil {
				return err
			}
		}
	}
	if !foundManifest {
		return errors.New(i18n.T("restore: file is not a mestrion backup (missing manifest)", "restore: arquivo não é um backup do mestrion (manifesto ausente)"))
	}
	return nil
}
