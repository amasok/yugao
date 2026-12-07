package approvalkey

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/amasok/yugao/internal/webauthn"
)

// WebCredentialsFile is the file of the keys that may approve in the browser
// (openspec/changes/archive/2026-12-07-web-approval design.md 3.1), next to the approval key.
const WebCredentialsFile = "web-credentials.json"

// webCredentialsLock is the lock the file is read again and written under.
const webCredentialsLock = "web-credentials.lock"

// webCredentialsPurpose is put before what the approval key signs for the file, so that
// its HMAC is never one of an approval's (those sign a JSON array, "[...").
const webCredentialsPurpose = "yugao-web-credentials/v1\x00"

// MaxWebCredentials is how many keys may be registered.
const MaxWebCredentials = 20

// maxWebCredentialsFile bounds the file read.
const maxWebCredentialsFile = 256 << 10

const webCredentialsWhat = "本人確認の鍵のファイル"

// ErrWebCredentialsSignature is why the file is not used: its HMAC does not check (it was
// written by something that does not have the approval key, or changed by hand).
var ErrWebCredentialsSignature = errors.New("本人確認の鍵のファイルの署名が合わないので使いません。TUI の W で登録し直してください")

// ErrWebCredentialsBroken is why the file is not used: it is not a file of keys this
// version reads.
var ErrWebCredentialsBroken = errors.New("本人確認の鍵のファイルを読めないので使いません。TUI の W で登録し直してください")

// ErrWebCredentialGone is why a sign count is not saved: the key is no longer registered
// (removed in the TUI after it was read).
var ErrWebCredentialGone = errors.New("この鍵は登録から消されています")

// ErrWebCredentialExists is why a key is not added: it is registered already.
var ErrWebCredentialExists = errors.New("この鍵はもう登録されています")

// ErrTooManyWebCredentials is why a key is not added: MaxWebCredentials are registered.
var ErrTooManyWebCredentials = fmt.Errorf("本人確認の鍵は %d 個までです。使わない鍵を消してください", MaxWebCredentials)

// WebCredentials is the file of the browser's keys, next to the approval key and checked
// like it (not a link, the user's own, 0600, outside the repository), with an HMAC of the
// approval key. It is the port app.WebCredentials. Each call reads the file again; the
// changes are made under web-credentials.lock on what is read under it.
type WebCredentials struct {
	key  *Key
	file *Key // the file's path, with the key's folders it must not be in
	now  func() time.Time
}

// NewWebCredentials is the file of the browser's keys next to key, signed with it.
func NewWebCredentials(key *Key) *WebCredentials {
	path := filepath.Join(filepath.Dir(key.path), WebCredentialsFile)
	return &WebCredentials{key: key, file: &Key{path: path, inside: key.inside}, now: time.Now}
}

// Path is the file.
func (w *WebCredentials) Path() string { return w.file.path }

// webCredentialsDoc is the file: the keys as they were signed, and their HMAC.
type webCredentialsDoc struct {
	Credentials json.RawMessage `json:"credentials"`
	MAC         string          `json:"mac"`
}

type webCredentialJSON struct {
	ID        string    `json:"id"`         // base64url
	PublicKey string    `json:"public_key"` // SPKI, base64url
	Alg       int       `json:"alg"`
	SignCount uint32    `json:"sign_count"`
	AAGUID    string    `json:"aaguid"` // hex
	CreatedAt time.Time `json:"created_at"`
}

// Load is the registered keys (none without a file).
func (w *WebCredentials) Load() ([]webauthn.Credential, error) {
	return w.read()
}

// Add registers c, stamping when when it has no time. A file that cannot be trusted (its
// HMAC does not check, there is no approval key, or it does not read) is set aside as
// web-credentials.json.bad-<time> and replaced by one holding c only: Add is called only
// when the user says y in the TUI, and it is how the error messages say to recover. A
// file in an unsafe place (a link, another user's, others may read it) is not replaced.
func (w *WebCredentials) Add(c webauthn.Credential) error {
	if len(c.ID) == 0 || len(c.ID) > webauthn.MaxCredentialID || len(c.PublicKey) == 0 || len(c.PublicKey) > webauthn.MaxPublicKey ||
		(c.Alg != webauthn.AlgES256 && c.Alg != webauthn.AlgRS256) || len(c.AAGUID) != 0 && len(c.AAGUID) != 16 {
		return errors.New("登録できない鍵です")
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = w.now()
	}
	c.CreatedAt = c.CreatedAt.UTC().Truncate(time.Second)
	return w.change(true, func(cs []webauthn.Credential) ([]webauthn.Credential, bool, error) {
		for _, x := range cs {
			if bytes.Equal(x.ID, c.ID) {
				return nil, false, ErrWebCredentialExists
			}
		}
		if len(cs) >= MaxWebCredentials {
			return nil, false, ErrTooManyWebCredentials
		}
		return append(cs, c), true, nil
	})
}

// Remove forgets the key id (nothing when it is not registered).
func (w *WebCredentials) Remove(id []byte) error {
	return w.change(false, func(cs []webauthn.Credential) ([]webauthn.Credential, bool, error) {
		out := cs[:0:0]
		for _, x := range cs {
			if !bytes.Equal(x.ID, id) {
				out = append(out, x)
			}
		}
		return out, len(out) != len(cs), nil
	})
}

// RaiseSignCount saves count for the key id when it is greater than the saved one, under
// the lock. A key that is not in the file (removed in the TUI meanwhile) is not added back
// (ErrWebCredentialGone). A count not greater than the saved one is webauthn.ErrSignCount
// (another approval with the same count came first, or the key was copied), unless both
// are 0 (Apple's passkeys).
func (w *WebCredentials) RaiseSignCount(id []byte, count uint32) error {
	return w.change(false, func(cs []webauthn.Credential) ([]webauthn.Credential, bool, error) {
		for i := range cs {
			if !bytes.Equal(cs[i].ID, id) {
				continue
			}
			switch {
			case count > cs[i].SignCount:
				cs[i].SignCount = count
				return cs, true, nil
			case count == 0 && cs[i].SignCount == 0:
				return cs, false, nil
			default:
				return nil, false, webauthn.ErrSignCount
			}
		}
		return nil, false, ErrWebCredentialGone
	})
}

// change reads the file again under the lock, and writes what f makes of it when it
// changed something. With reset, a file that cannot be trusted is set aside and taken as
// empty (see Add).
func (w *WebCredentials) change(reset bool, f func([]webauthn.Credential) ([]webauthn.Credential, bool, error)) error {
	if err := w.file.checkPlace(); err != nil {
		return err
	}
	dir := filepath.Dir(w.file.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := checkDir(dir, fi); err != nil {
		return err
	}
	unlock, err := lockFileAs(filepath.Join(dir, webCredentialsLock), "本人確認の鍵のファイルを、ほかのプロセスが使っています")
	if err != nil {
		return err
	}
	defer unlock()
	cs, err := w.read()
	if err != nil && reset && (errors.Is(err, ErrWebCredentialsSignature) || errors.Is(err, ErrNoKey) || errors.Is(err, ErrWebCredentialsBroken)) {
		bad := fmt.Sprintf("%s.bad-%d", w.file.path, w.now().UnixNano())
		if rerr := os.Rename(w.file.path, bad); rerr != nil {
			return rerr
		}
		cs, err = nil, nil
	}
	if err != nil {
		return err
	}
	cs, changed, err := f(cs)
	if err != nil || !changed {
		return err
	}
	return w.write(cs)
}

// read reads and checks the file: its place, that it is the user's own and only theirs,
// its size, its HMAC and its keys.
func (w *WebCredentials) read() ([]webauthn.Credential, error) {
	path := w.file.path
	if err := w.file.checkPlace(); err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	if fi, err := os.Lstat(dir); err == nil {
		if err := checkDir(dir, fi); err != nil {
			return nil, err
		}
	}
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := checkFileAs(webCredentialsWhat, path, fi); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi2, err := f.Stat(); err != nil || !os.SameFile(fi, fi2) {
		return nil, fmt.Errorf("%s (%s) が読む間にすり替わったので使いません", webCredentialsWhat, path)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxWebCredentialsFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxWebCredentialsFile {
		return nil, fmt.Errorf("%s (%s) が大きすぎます: %w", webCredentialsWhat, path, ErrWebCredentialsBroken)
	}
	var doc webCredentialsDoc
	if err := strictJSON(b, &doc); err != nil || len(doc.Credentials) == 0 {
		return nil, fmt.Errorf("%s (%s): %w", webCredentialsWhat, path, ErrWebCredentialsBroken)
	}
	ok, err := w.key.Verify(signedCredentials(doc.Credentials), doc.MAC)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrWebCredentialsSignature
	}
	var list []webCredentialJSON
	if err := strictJSON(doc.Credentials, &list); err != nil || len(list) > MaxWebCredentials {
		return nil, fmt.Errorf("%s (%s): %w", webCredentialsWhat, path, ErrWebCredentialsBroken)
	}
	out := make([]webauthn.Credential, 0, len(list))
	for _, j := range list {
		c, err := fromJSON(j)
		if err != nil {
			return nil, fmt.Errorf("%s (%s) の%s: %w", webCredentialsWhat, path, err, ErrWebCredentialsBroken)
		}
		for _, x := range out {
			if bytes.Equal(x.ID, c.ID) {
				return nil, fmt.Errorf("%s (%s) に同じ鍵が 2 つあります: %w", webCredentialsWhat, path, ErrWebCredentialsBroken)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// write signs cs and writes the file through a new file renamed over it (0600).
func (w *WebCredentials) write(cs []webauthn.Credential) error {
	list := make([]webCredentialJSON, 0, len(cs))
	for _, c := range cs {
		list = append(list, webCredentialJSON{
			ID:        base64.RawURLEncoding.EncodeToString(c.ID),
			PublicKey: base64.RawURLEncoding.EncodeToString(c.PublicKey),
			Alg:       c.Alg,
			SignCount: c.SignCount,
			AAGUID:    hex.EncodeToString(c.AAGUID),
			CreatedAt: c.CreatedAt,
		})
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	mac, err := w.key.Sign(signedCredentials(raw))
	if err != nil {
		return err
	}
	b, err := json.Marshal(webCredentialsDoc{Credentials: raw, MAC: mac})
	if err != nil {
		return err
	}
	dir := filepath.Dir(w.file.path)
	f, err := os.CreateTemp(dir, ".web-credentials-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, w.file.path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	syncDir(dir)
	return nil
}

func signedCredentials(raw []byte) []byte {
	return append([]byte(webCredentialsPurpose), raw...)
}

func fromJSON(j webCredentialJSON) (webauthn.Credential, error) {
	id, err := base64.RawURLEncoding.Strict().DecodeString(j.ID)
	if err != nil || len(id) == 0 || len(id) > webauthn.MaxCredentialID {
		return webauthn.Credential{}, errors.New("鍵の id")
	}
	pub, err := base64.RawURLEncoding.Strict().DecodeString(j.PublicKey)
	if err != nil || len(pub) == 0 || len(pub) > webauthn.MaxPublicKey {
		return webauthn.Credential{}, errors.New("公開鍵")
	}
	if j.Alg != webauthn.AlgES256 && j.Alg != webauthn.AlgRS256 {
		return webauthn.Credential{}, errors.New("鍵の種類")
	}
	aaguid, err := hex.DecodeString(j.AAGUID)
	if err != nil || len(aaguid) != 0 && len(aaguid) != 16 {
		return webauthn.Credential{}, errors.New("認証器の種類")
	}
	if len(aaguid) == 0 {
		aaguid = nil
	}
	return webauthn.Credential{ID: id, PublicKey: pub, Alg: j.Alg, SignCount: j.SignCount, AAGUID: aaguid, CreatedAt: j.CreatedAt}, nil
}

// strictJSON decodes b into v, refusing unknown fields and anything after the value.
func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}
