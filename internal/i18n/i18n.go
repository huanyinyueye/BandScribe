// Package i18n holds BandScribe's words in 繁體中文 and English. Each
// language is a folder of JSON files under locales/, one per namespace; a key
// is "<file>.<name>", e.g. "desktop.settings". The WebView imports the same
// files (gui/src/shared/i18n.ts), so the shell, the API and the pages share
// one dictionary.
//
// Placeholders are {name}. A key with a "_one" twin uses the twin when the
// "count" argument is 1 (English plurals).
package i18n

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const (
	Chinese = "zh-TW"
	English = "en"
	// Header carries the UI language on API requests; the WebView also sets Cookie.
	Header = "X-BandScribe-Lang"
	Cookie = "bandscribe-lang"
)

//go:embed locales
var files embed.FS

var dicts = map[string]map[string]string{}

func init() {
	for _, lang := range []string{Chinese, English} {
		dict := map[string]string{}
		names, _ := fs.Glob(files, "locales/"+lang+"/*.json")
		for _, name := range names {
			data, err := files.ReadFile(name)
			if err != nil {
				panic(err)
			}
			var entries map[string]string
			if err := json.Unmarshal(data, &entries); err != nil {
				panic(fmt.Sprintf("i18n %s: %v", name, err))
			}
			ns := strings.TrimSuffix(path.Base(name), ".json")
			for key, text := range entries {
				dict[ns+"."+key] = text
			}
		}
		dicts[lang] = dict
	}
}

// Normalize maps a locale tag to a supported language: any Chinese is
// 繁體中文, anything else English. Empty stays empty.
func Normalize(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	switch {
	case tag == "":
		return ""
	case strings.HasPrefix(tag, "zh"):
		return Chinese
	default:
		return English
	}
}

// Has reports whether key is in the dictionary.
func Has(key string) bool {
	_, ok := dicts[Chinese][key]
	return ok
}

// T returns key's text in lang with args as name/value pairs:
// T(lang, "api.barOverflow", "bar", 3). An unknown key comes back as is.
func T(lang, key string, args ...any) string {
	dict := dicts[Normalize(lang)]
	if dict == nil {
		dict = dicts[Chinese]
	}
	values := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		values[fmt.Sprint(args[i])] = fmt.Sprint(args[i+1])
	}
	text, ok := "", false
	if values["count"] == "1" {
		text, ok = dict[key+"_one"]
	}
	if !ok {
		text, ok = dict[key]
	}
	if !ok {
		if text, ok = dicts[Chinese][key]; !ok {
			return key
		}
	}
	if len(values) == 0 || !strings.Contains(text, "{") {
		return text
	}
	pairs := make([]string, 0, len(values)*2)
	for name, value := range values {
		pairs = append(pairs, "{"+name+"}", value)
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// FromRequest is the language a request asks for: the header, the cookie,
// then Accept-Language; 繁體中文 when none says.
func FromRequest(r *http.Request) string {
	if lang := Normalize(r.Header.Get(Header)); lang != "" {
		return lang
	}
	if cookie, err := r.Cookie(Cookie); err == nil {
		if lang := Normalize(cookie.Value); lang != "" {
			return lang
		}
	}
	accept, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	if lang := Normalize(strings.Split(accept, ";")[0]); lang != "" {
		return lang
	}
	return Chinese
}

// Message is an error whose text is a dictionary key, translated where it
// is shown. Error() gives the English text, for logs.
type Message struct {
	Key  string
	Args []any
}

func New(key string, args ...any) *Message { return &Message{Key: key, Args: args} }

func (m *Message) Error() string         { return T(English, m.Key, m.Args...) }
func (m *Message) In(lang string) string { return T(lang, m.Key, m.Args...) }

// Text is err in lang: a Message translated, anything else as it is.
func Text(lang string, err error) string {
	var message *Message
	if errors.As(err, &message) {
		return message.In(lang)
	}
	return err.Error()
}
