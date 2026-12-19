package backup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"filippo.io/age"

	"github.com/winstonajr/mestrion/internal/i18n"
)

const ageHeader = "age-encryption.org/v1"

// IsEncrypted reports whether file starts with the age file format header.
func IsEncrypted(file string) (bool, error) {
	f, err := os.Open(file)
	if err != nil {
		return false, fmt.Errorf(i18n.T("backup: open archive: %w", "backup: abrir arquivo: %w"), err)
	}
	defer f.Close()
	reader := bufio.NewReader(f)
	header, err := reader.Peek(len(ageHeader))
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return false, fmt.Errorf(i18n.T("backup: read archive header: %w", "backup: ler cabeçalho do arquivo: %w"), err)
	}
	return strings.HasPrefix(string(header), ageHeader), nil
}

func archiveReader(f *os.File, identities []age.Identity) (io.Reader, error) {
	reader := bufio.NewReader(f)
	header, err := reader.Peek(len(ageHeader))
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return nil, fmt.Errorf(i18n.T("restore: read archive header: %w", "restore: ler cabeçalho do arquivo: %w"), err)
	}
	if !strings.HasPrefix(string(header), ageHeader) {
		return reader, nil
	}
	if len(identities) == 0 {
		return nil, errors.New(i18n.T("restore: encrypted backup; provide an identity or passphrase", "restore: backup criptografado; informe uma identidade ou senha"))
	}
	plain, err := age.Decrypt(reader, identities...)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("restore: decrypt age backup: %w", "restore: descriptografar backup age: %w"), err)
	}
	return plain, nil
}
