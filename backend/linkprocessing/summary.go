package linkprocessing

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"unicode"
)

type SummaryConfig struct {
	Endpoint string
	APIKey   string
	Model    string
	id       string
}

func SummaryConfigFromEnv() SummaryConfig {
	base := strings.TrimSpace(os.Getenv("OPENAI_BASE_URL"))
	key := strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	model := strings.TrimSpace(os.Getenv("OPENAI_MODEL"))
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(base, "#") ||
		key == "" || strings.ContainsFunc(key, unicode.IsSpace) || strings.ContainsFunc(key, unicode.IsControl) ||
		model == "" || strings.ContainsFunc(model, unicode.IsControl) {
		return SummaryConfig{}
	}
	endpoint := strings.TrimRight(u.String(), "/") + "/chat/completions"
	digest := sha256.Sum256([]byte(endpoint + "\x00" + model + "\x00" + key))
	return SummaryConfig{Endpoint: endpoint, APIKey: key, Model: model, id: hex.EncodeToString(digest[:])}
}

func (c SummaryConfig) ID() string    { return c.id }
func (c SummaryConfig) Enabled() bool { return c.id != "" }
