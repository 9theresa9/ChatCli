package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/9theresa9/ChatCli/internal/mailbox"
)

type config struct{ listen, data, cert, key, pairs string }

func (c config) load() (tls.Certificate, [][2]string, error) {
	var empty tls.Certificate
	addr, err := netip.ParseAddrPort(c.listen)
	if err != nil || addr.Port() == 0 || addr.Addr().IsMulticast() || addr.Addr().Zone() != "" {
		return empty, nil, errors.New("use -listen with an explicit IP and port 1..65535")
	}
	dir, err := filepath.EvalSymlinks(c.data)
	if err != nil || !filepath.IsAbs(c.data) || dir != c.data || filepath.Dir(dir) == dir {
		return empty, nil, errors.New("use an absolute non-root -data directory without symlinks")
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || !privateStorage(st) {
		return empty, nil, errors.New("use an existing private -data directory (0700)")
	}
	db, err := os.Lstat(filepath.Join(dir, "mailbox.db"))
	if err == nil {
		if !db.Mode().IsRegular() || !privateStorage(db) {
			return empty, nil, errors.New("unsafe mailbox.db file or permissions")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return empty, nil, errors.New("cannot inspect mailbox.db")
	}
	raw, err := readFile(c.pairs, 16<<10, true)
	if err != nil {
		return empty, nil, errors.New("cannot read private -pairs file")
	}
	var rows [][]string
	if json.Unmarshal(raw, &rows) != nil || len(rows) > mailbox.MaxPairs {
		return empty, nil, errors.New("expected a JSON array of up to 45 device pairs")
	}
	pairs := make([][2]string, len(rows))
	for i, row := range rows {
		if len(row) != 2 {
			return empty, nil, errors.New("each pair requires exactly two device IDs")
		}
		pairs[i] = [2]string(row)
	}
	if mailbox.ValidatePairs(pairs) != nil {
		return empty, nil, errors.New("use unique pairs of distinct ChatCli IDs (1..45 pairs, up to 10 devices)")
	}
	chain, err := readFile(c.cert, 1<<20, false)
	if err != nil {
		return empty, nil, errors.New("cannot read -cert PEM file")
	}
	key, err := readFile(c.key, 64<<10, true)
	if err != nil {
		return empty, nil, errors.New("cannot read private -key PEM file")
	}
	defer clear(key)
	cert, err := tls.X509KeyPair(chain, key)
	if err != nil || cert.Leaf == nil {
		return empty, nil, errors.New("invalid TLS certificate or mismatched key")
	}
	now := time.Now()
	leaf := cert.Leaf
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) || len(leaf.DNSNames)+len(leaf.IPAddresses) == 0 {
		return empty, nil, errors.New("TLS certificate needs valid dates and a DNS or IP subject alternative name")
	}
	if len(leaf.ExtKeyUsage)+len(leaf.UnknownExtKeyUsage) > 0 && !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) && !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageAny) {
		return empty, nil, errors.New("TLS certificate must permit server authentication")
	}
	return cert, pairs, nil
}

func readFile(path string, limit int64, private bool) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit || runtime.GOOS != "windows" && (st.Mode().Perm()&0022 != 0 || private && st.Mode().Perm()&0077 != 0) {
		return nil, os.ErrPermission
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if current, err := f.Stat(); err != nil || !os.SameFile(st, current) {
		return nil, os.ErrPermission
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		clear(raw)
		return nil, os.ErrInvalid
	}
	return raw, nil
}
