package agenttoken

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/tink-crypto/tink-go/v2/tink"
)

// sealedPrefix marks a sealed value, as session.DBStore's does.
const sealedPrefix = "v1."

// sealedColumn names the value an offline token's associated data binds
// it to. A waiting revocation keeps the live row's value unchanged
// (store.OfflineTokens.MarkRevoking), so both tables' sealed columns are one
// column here.
const sealedColumn = "offline_token"

// errUnsealed is a stored value that does not open with the key: another
// key, another person's, or not sealed.
var errUnsealed = errors.New("the stored offline token does not open")

// vault seals and opens offline tokens with the sessions key, as
// session.DBStore.seal and open do for a session's provider tokens.
type vault struct {
	key tink.AEAD
}

// offlineAD binds a sealed offline token to its person and column, so one
// copied onto another person's row does not open.
func offlineAD(person string) []byte {
	b, _ := json.Marshal([]string{"javo person offline token v1", person, sealedColumn})
	return b
}

func (v vault) seal(person, offline string) (string, error) {
	if offline == "" {
		return "", errors.New("seal an empty offline token")
	}
	ct, err := v.key.Encrypt([]byte(offline), offlineAD(person))
	if err != nil {
		return "", fmt.Errorf("seal the offline token: %w", err)
	}
	return sealedPrefix + base64.RawStdEncoding.EncodeToString(ct), nil
}

func (v vault) open(person, sealed string) (string, error) {
	b64, ok := strings.CutPrefix(sealed, sealedPrefix)
	if !ok {
		return "", errUnsealed
	}
	ct, err := base64.RawStdEncoding.DecodeString(b64)
	if err != nil {
		return "", errUnsealed
	}
	pt, err := v.key.Decrypt(ct, offlineAD(person))
	if err != nil || len(pt) == 0 {
		return "", errUnsealed
	}
	return string(pt), nil
}
