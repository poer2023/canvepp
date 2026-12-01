package companion

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	identityFile = "identity.pem"
	devicesFile  = "devices.json"
)

// Device identifies a paired device without exposing its credential.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type storedDevice struct {
	Device
	TokenHash string `json:"tokenHash"`
}

type storedGrants struct {
	Version int            `json:"version"`
	Devices []storedDevice `json:"devices"`
}

type grants map[[sha256.Size]byte]Device

func readGrants(dir string) (grants, error) {
	result := make(grants)
	data, err := os.ReadFile(filepath.Join(dir, devicesFile))
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	var saved storedGrants
	if err := json.Unmarshal(data, &saved); err != nil || saved.Version != Version {
		return nil, errors.New("companion device grants have an invalid format")
	}
	ids := make(map[string]bool, len(saved.Devices))
	for _, grant := range saved.Devices {
		digest, err := parseDigest(grant.TokenHash)
		if err != nil || grant.ID == "" || grant.Name == "" || ids[grant.ID] {
			return nil, errors.New("companion device grant is invalid")
		}
		if _, exists := result[digest]; exists {
			return nil, errors.New("companion device grant appears more than once")
		}
		ids[grant.ID] = true
		result[digest] = grant.Device
	}
	return result, nil
}

func writeGrants(dir string, devices grants) error {
	saved := storedGrants{Version: Version, Devices: make([]storedDevice, 0, len(devices))}
	for token, device := range devices {
		saved.Devices = append(saved.Devices, storedDevice{Device: device, TokenHash: hex.EncodeToString(token[:])})
	}
	slices.SortFunc(saved.Devices, func(a, b storedDevice) int { return strings.Compare(a.ID, b.ID) })
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return writePrivateFile(filepath.Join(dir, devicesFile), data)
}

func loadIdentity(dir string) (tls.Certificate, error) {
	path := filepath.Join(dir, identityFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// A state directory with existing grants must keep the certificate they trust.
		if _, err := os.Stat(filepath.Join(dir, devicesFile)); !errors.Is(err, os.ErrNotExist) {
			return tls.Certificate{}, errors.New("companion identity is missing from an existing pairing directory")
		}
		data, err = createIdentity()
		if err == nil {
			err = writePrivateFile(path, data)
		}
	}
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(data, data)
}

func createIdentity() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	serial.SetBit(serial, 128, 1)
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Canvepp Companion"},
		NotBefore:    now.Add(-24 * time.Hour),
		NotAfter:     now.AddDate(20, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, err
	}
	privateKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateKey})...), nil
}

func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".companion-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	// Flush the rename where directory sync is supported. The replacement is
	// already visible and cannot be rolled back if directory sync is unavailable.
	if parent, err := os.Open(dir); err == nil {
		_ = parent.Sync()
		_ = parent.Close()
	}
	return nil
}

// Hold the state lock while the listener is running so another process cannot
// use a stale copy of this identity's grants or overwrite a revocation.
func openStateLock(dir string) (*os.File, error) {
	file, err := os.OpenFile(filepath.Join(dir, "state.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockStateFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("lock companion state directory: %w", err)
	}
	return file, nil
}

func newSecret() (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(secret[:]), nil
}

func secretHash(secret string) ([sha256.Size]byte, bool) {
	var data [32]byte
	if len(secret) != base64.RawURLEncoding.EncodedLen(len(data)) {
		return [sha256.Size]byte{}, false
	}
	n, err := base64.RawURLEncoding.Strict().Decode(data[:], []byte(secret))
	if err != nil || n != len(data) {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256(data[:]), true
}

func parseDigest(digest string) (key [sha256.Size]byte, err error) {
	if len(digest) != hex.EncodedLen(len(key)) {
		return key, errors.New("invalid SHA-256 fingerprint")
	}
	if _, err := hex.Decode(key[:], []byte(digest)); err != nil {
		return key, errors.New("invalid SHA-256 fingerprint")
	}
	return key, nil
}
