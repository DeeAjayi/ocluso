package keyfile

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// What a file can be.
const (
	SSH    = "ssh"
	Apple  = "apple"
	GitHub = "github-app"
	Google = "google"
	AWS    = "aws-csv" // two ordinary keys, not a key file
	Cert   = "certificate"
	PEM    = "pem"
	Bundle = "bundle" // .p12, .pfx
	Java   = "keystore"
	PuTTY  = "putty"
)

// Found is a file that is a key. It never holds the key itself.
type Found struct {
	Path    string     `json:"path"`
	Kind    string     `json:"kind"`
	Label   string     `json:"label"`             // "Apple signing key"
	ID      string     `json:"id,omitempty"`      // the provider's id for it, or what it belongs to
	Name    string     `json:"name"`              // a name for it in ocluso
	Env     string     `json:"env,omitempty"`     // the variable programs look in for its path
	Ends    *time.Time `json:"ends,omitempty"`    // only if the file itself says so
	Added   time.Time  `json:"added"`             // when the file came here
	Locked  bool       `json:"locked,omitempty"`  // has a passphrase
	Pub     string     `json:"pub,omitempty"`     // SSH: the public half
	Print   string     `json:"print,omitempty"`   // SSH: its fingerprint
	Site    string     `json:"site,omitempty"`    // where it was downloaded from
	Sum     string     `json:"sum"`               // of the contents, to find copies
	More    string     `json:"-"`                 // what else is in the file, so that it can't go
	Several bool       `json:"-"`                 // holds several private keys
	Copies  []string   `json:"copies,omitempty"`  // the same file again, next to it
	UsedBy  []string   `json:"used_by,omitempty"` // files that mention its path
	Binary  bool       `json:"-"`
	AWSKeys [2]string  `json:"-"` // AWS: id and secret
}

var (
	notName   = regexp.MustCompile(`[^A-Za-z0-9]+`)
	appleFile = regexp.MustCompile(`^(AuthKey|ApiKey|SubscriptionKey)_([A-Z0-9]{8,12})\b.*\.p8$`)
	githubPEM = regexp.MustCompile(`^(.+?)\.\d{4}-\d{2}-\d{2}\.private-key\b.*\.pem$`)
	extra     = regexp.MustCompile(`(?i)( copy( \d+)?| ?\(\d+\)| \d+)$`)
)

func envName(s string) string {
	s = strings.Trim(strings.ToUpper(notName.ReplaceAllString(s, "_")), "_")
	if s == "" || s[0] >= '0' && s[0] <= '9' {
		s = "KEY_" + s
	}
	if len(s) > 50 {
		s = strings.Trim(s[:50], "_")
	}
	return s
}

// Read looks at one file. It returns nil if the file is not a key.
func Read(path string) (*Found, []byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() < 40 || fi.Size() > MaxSize {
		return nil, nil, nil
	}
	fd, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer fd.Close()
	b, err := io.ReadAll(io.LimitReader(fd, MaxSize+1))
	if err != nil {
		return nil, nil, err
	}
	f := &Found{Path: path, Added: fi.ModTime().UTC(), Site: site(path)}
	if !f.detect(b) {
		return nil, nil, nil
	}
	s := sha256.Sum256(b)
	f.Sum = hex.EncodeToString(s[:])
	return f, b, nil
}

func (f *Found) detect(b []byte) bool {
	file := filepath.Base(f.Path)
	ext := strings.ToLower(filepath.Ext(file))
	stem := extra.ReplaceAllString(strings.TrimSuffix(file, filepath.Ext(file)), "")
	f.Name = envName(stem)
	text := bytes.TrimSpace(b)
	switch {
	case ext == ".p12" || ext == ".pfx":
		f.Kind, f.Label, f.Binary, f.Locked = Bundle, "Certificate with its key", true, true // with a password of its own, as a rule
		return wholeDER(b)
	case ext == ".jks" || ext == ".keystore":
		f.Kind, f.Label, f.Binary, f.Locked = Java, "App signing keystore", true, true
		return bytes.HasPrefix(b, []byte{0xFE, 0xED, 0xFE, 0xED}) || wholeDER(b)
	case bytes.HasPrefix(text, []byte("PuTTY-User-Key-File-")):
		f.Kind, f.Label, f.Locked = PuTTY, "PuTTY key", !bytes.Contains(text, []byte("\nEncryption: none"))
		return true
	case len(text) > 0 && text[0] == '{':
		return f.google(text)
	case ext == ".csv":
		return f.aws(b)
	}
	return f.pem(b, stem)
}

// wholeDER reports whether b is one complete DER value: a download that is
// still coming in is not.
func wholeDER(b []byte) bool {
	var v asn1.RawValue
	rest, err := asn1.Unmarshal(b, &v)
	return err == nil && len(rest) == 0 && b[0] == 0x30
}

func (f *Found) google(b []byte) bool {
	var j struct {
		Type, Project string
		ProjectID     string `json:"project_id"`
		KeyID         string `json:"private_key_id"`
		Key           string `json:"private_key"`
		Email         string `json:"client_email"`
	}
	if json.Unmarshal(b, &j) != nil || j.Type != "service_account" || !strings.Contains(j.Key, "PRIVATE KEY") {
		return false
	}
	f.Kind, f.Label, f.ID, f.Env = Google, "Google service account", j.Email, "GOOGLE_APPLICATION_CREDENTIALS"
	f.Name = envName("gcp_" + strings.SplitN(j.Email, "@", 2)[0])
	return true
}

// aws reads what the AWS console calls "Download .csv file".
func (f *Found) aws(b []byte) bool {
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))).ReadAll()
	if err != nil || len(rows) < 2 {
		return false
	}
	id, secret := -1, -1
	for i, h := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "access key id":
			id = i
		case "secret access key":
			secret = i
		}
	}
	if id < 0 || secret < 0 || id >= len(rows[1]) || secret >= len(rows[1]) || rows[1][secret] == "" {
		return false
	}
	f.Kind, f.Label, f.Name = AWS, "AWS access key", "AWS_ACCESS_KEY_ID"
	if len(rows) > 2 {
		f.More = "it holds the keys of several users"
	}
	for i, h := range rows[0] {
		if h = strings.ToLower(h); rows[1][i] != "" && (strings.Contains(h, "password") || strings.Contains(h, "login")) && f.More == "" {
			f.More = "it also holds a sign-in for the AWS website"
		}
	}
	f.AWSKeys = [2]string{strings.TrimSpace(rows[1][id]), strings.TrimSpace(rows[1][secret])}
	return true
}

func (f *Found) pem(b []byte, stem string) bool {
	var key *pem.Block
	for rest := b; ; {
		var p *pem.Block
		if p, rest = pem.Decode(rest); p == nil {
			break
		}
		if strings.HasSuffix(p.Type, "PRIVATE KEY") || p.Type == "PGP PRIVATE KEY BLOCK" {
			f.Several = key != nil
			if key == nil {
				key = p
			}
		}
		if p.Type == "CERTIFICATE" && f.Ends == nil {
			if c, err := x509.ParseCertificate(p.Bytes); err == nil && !c.IsCA {
				end := c.NotAfter.UTC()
				f.Ends, f.ID = &end, c.Subject.CommonName
			}
		}
	}
	if key == nil || key.Type == "PGP PRIVATE KEY BLOCK" {
		return false
	}
	file := filepath.Base(f.Path)
	k, err := ssh.ParseRawPrivateKey(pem.EncodeToMemory(key))
	var locked *ssh.PassphraseMissingError
	if errors.As(err, &locked) || key.Type == "ENCRYPTED PRIVATE KEY" {
		f.Locked = true
		if locked != nil && locked.PublicKey != nil {
			f.setPub(locked.PublicKey)
		}
	} else if err != nil && key.Type == "OPENSSH PRIVATE KEY" {
		return false // a key on a security key, which stays where it is
	} else if err == nil {
		if p := Public(k); p != nil {
			f.setPub(p)
		}
	}
	if m := appleFile.FindStringSubmatch(file); m != nil {
		f.Kind, f.Label, f.ID, f.Name, f.Pub, f.Print = Apple, "Apple signing key", m[2], "APPLE_KEY_"+m[2], "", ""
		return true
	}
	if m := githubPEM.FindStringSubmatch(file); m != nil {
		f.Kind, f.Label, f.ID, f.Name, f.Pub, f.Print = GitHub, "GitHub App key", m[1], envName(m[1]+"_app_key"), "", ""
		return true
	}
	inSSH := filepath.Base(filepath.Dir(f.Path)) == ".ssh"
	if f.Ends == nil && (key.Type == "OPENSSH PRIVATE KEY" || inSSH || strings.Contains(f.Site, "amazon")) {
		f.Kind, f.Label = SSH, "SSH key"
		f.Name = "ssh-" + strings.Trim(strings.ToLower(notName.ReplaceAllString(strings.TrimPrefix(stem, "id_"), "-")), "-")
		return f.Pub != "" || f.Locked
	}
	f.Pub, f.Print = "", ""
	f.Kind, f.Label = PEM, "Private key"
	if f.Ends != nil {
		f.Kind, f.Label = Cert, "Certificate with its key"
	}
	return true
}

func (f *Found) setPub(p ssh.PublicKey) {
	f.Pub, f.Print = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(p))), ssh.FingerprintSHA256(p)
}

// Public returns the public half of a parsed private key.
func Public(k any) ssh.PublicKey {
	switch x := k.(type) {
	case *ed25519.PrivateKey:
		p, _ := ssh.NewPublicKey(x.Public())
		return p
	case ed25519.PrivateKey:
		p, _ := ssh.NewPublicKey(x.Public())
		return p
	case *rsa.PrivateKey:
		p, _ := ssh.NewPublicKey(x.Public())
		return p
	case *ecdsa.PrivateKey:
		p, _ := ssh.NewPublicKey(x.Public())
		return p
	}
	return nil
}

// Unlock returns an SSH private key without its passphrase, in OpenSSH's own
// format. ErrPassphrase means that it is missing or wrong.
func Unlock(b []byte, passphrase string) ([]byte, ssh.PublicKey, error) {
	if key := privateBlock(b); key != nil { // there may be certificates around it
		b = pem.EncodeToMemory(key)
	}
	k, err := ssh.ParseRawPrivateKey(b)
	var locked *ssh.PassphraseMissingError
	if errors.As(err, &locked) || err != nil && bytes.Contains(b, []byte("ENCRYPTED PRIVATE KEY")) {
		if passphrase == "" {
			return nil, nil, ErrPassphrase
		}
		k, err = ssh.ParseRawPrivateKeyWithPassphrase(b, []byte(passphrase))
		if errors.Is(err, x509.IncorrectPasswordError) {
			return nil, nil, ErrPassphrase
		}
	}
	if err != nil {
		return nil, nil, err
	}
	pub := Public(k)
	if pub == nil {
		return nil, nil, errors.New("this kind of SSH key can't be kept in ocluso")
	}
	p, err := ssh.MarshalPrivateKey(k, "")
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(p), pub, nil
}

// Lock returns an SSH private key protected by a passphrase, for a spare copy
// that any ssh can read.
func Lock(b []byte, passphrase string) ([]byte, error) {
	k, err := ssh.ParseRawPrivateKey(b)
	if err != nil {
		return nil, err
	}
	p, err := ssh.MarshalPrivateKeyWithPassphrase(k, "", []byte(passphrase))
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(p), nil
}

// ErrPassphrase: the key has a passphrase, and it was not given or is wrong.
var ErrPassphrase = errors.New("wrong passphrase")

func privateBlock(b []byte) *pem.Block {
	for {
		var p *pem.Block
		if p, b = pem.Decode(b); p == nil || strings.HasSuffix(p.Type, "PRIVATE KEY") {
			return p
		}
	}
}

const base64Letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

// Parts are the pieces of a key file to hide in a command's output: the
// private key's own lines, and the whole file as base64, which is how programs
// tend to print a file. Anything else a program makes of it is not recognised.
func Parts(b []byte, binary bool) (out []string) {
	lines := func(s string, least int) {
		for _, l := range strings.Fields(s) {
			if len(l) >= least && strings.Trim(l, base64Letters) == "" {
				out = append(out, l)
			}
		}
	}
	if !binary {
		text := strings.ReplaceAll(string(b), `\n`, "\n") // inside JSON
		for _, part := range strings.Split(text, "-----BEGIN ")[1:] {
			if title, _, _ := strings.Cut(part, "\n"); strings.Contains(title, "PRIVATE KEY") {
				body, _, _ := strings.Cut(part, "-----END ")
				lines(body, 16)
			}
		}
		if len(out) == 0 { // PuTTY
			lines(text, 24)
		}
	}
	if len(b) > 32<<10 { // hiding all of something this large takes too long
		b = b[:32<<10]
	}
	whole := base64.StdEncoding.EncodeToString(b)
	for _, width := range []int{64, 76} {
		for i := 0; i+16 <= len(whole); i += width {
			out = append(out, whole[i:min(i+width, len(whole))])
		}
	}
	if binary {
		for i := 0; i+16 <= len(b); i += 48 {
			out = append(out, string(b[i:min(i+48, len(b))]))
		}
	}
	return out
}

// Scan returns the keys directly in dir, each once, with its copies.
func Scan(dir string) ([]*Found, error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []*Found
	bySum := map[string]*Found{}
	for _, e := range es {
		if !e.Type().IsRegular() || !Likely(e.Name(), filepath.Base(dir) == ".ssh") {
			continue
		}
		f, _, err := Read(filepath.Join(dir, e.Name()))
		if err != nil || f == nil {
			continue
		}
		if first := bySum[f.Sum]; first != nil {
			// "key.pem" is the file, "key (1).pem" the copy.
			if len(f.Path) < len(first.Path) {
				first.Path, f.Path = f.Path, first.Path
			}
			first.Copies = append(first.Copies, f.Path)
			continue
		}
		bySum[f.Sum] = f
		out = append(out, f)
	}
	return out, nil
}

// Likely goes by the name alone, so that not every download is opened.
func Likely(name string, inSSH bool) bool {
	if inSSH {
		return !strings.HasSuffix(name, ".pub") && !strings.HasSuffix(name, BackupSuffix) && !strings.HasPrefix(name, "known_hosts") && name != "config" && name != "authorized_keys"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pem", ".p8", ".p12", ".pfx", ".key", ".ppk", ".jks", ".keystore", ".json", ".csv":
		return true
	}
	return strings.HasPrefix(name, "id_") && !strings.HasSuffix(name, ".pub")
}

// BackupSuffix ends the name of a spare copy with a passphrase.
const BackupSuffix = ".ocluso-backup"
