package agdata

import "sort"

// Language is one African language with open speech or text data, for the multilingual
// assistant (Gates Foundation / Google.org fund these datasets through Masakhane and partners).
type Language struct {
	Code     string   `json:"code"` // ISO 639-3, as the datasets use it
	Name     string   `json:"name"`
	Speech   bool     `json:"speech"`   // recordings for speech recognition or voice
	Text     bool     `json:"text"`     // translation pairs
	Datasets []string `json:"datasets"` // ids in Datasets()
	// CommercialOK is true when at least one dataset for it allows commercial use.
	CommercialOK bool `json:"commercialOk"`
}

// Dataset is one open dataset and what its license allows.
type Dataset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"` // speech or text
	License      string `json:"license"`
	CommercialOK bool   `json:"commercialOk"`
	URL          string `json:"url"`
	Note         string `json:"note"`
}

// Datasets lists the open datasets behind the language catalogue. Licenses checked on the
// dataset cards, December 2026.
func Datasets() []Dataset {
	return []Dataset{
		{ID: "waxal-asr", Name: "WAXAL speech recognition (Google Research and African universities)", Kind: "speech",
			License: "CC BY 4.0 / CC BY-SA 4.0", CommercialOK: true, URL: "https://huggingface.co/datasets/google/WaxalNLP",
			Note: "Transcribed speech for speech-to-text: farmers can talk to the assistant."},
		{ID: "waxal-tts", Name: "WAXAL voice (text-to-speech)", Kind: "speech",
			License: "CC BY 4.0 / CC BY-SA 4.0", CommercialOK: true, URL: "https://huggingface.co/datasets/google/WaxalNLP",
			Note: "Studio recordings for text-to-speech: the assistant can answer by voice."},
		{ID: "mafand", Name: "MAFAND-MT translation (Masakhane)", Kind: "text",
			License: "CC BY-NC 4.0", CommercialOK: false, URL: "https://huggingface.co/datasets/masakhane/mafand",
			Note: "English/French ↔ African news translation. Non-commercial: for testing translation quality only, not for training a product model."},
	}
}

var waxalASR = []string{"ach", "aka", "amh", "dag", "dga", "ewe", "ful", "kpo", "lin", "lug", "mas", "mlg", "nyn", "orm", "sid", "sna", "sog", "tir", "wal"}
var waxalTTS = []string{"ach", "bau", "ewe", "fat", "ful", "hau", "ibo", "kik", "lug", "luo", "nyn", "pcm", "swa", "twi", "yor"}
var mafand = []string{"amh", "bam", "bbj", "ewe", "fon", "hau", "ibo", "kin", "lug", "luo", "mos", "pcm", "nya", "sna", "swa", "tsn", "twi", "wol", "xho", "yor", "zul"}

var langNames = map[string]string{
	"ach": "Acholi", "aka": "Akan", "amh": "Amharic", "bam": "Bambara", "bau": "Bada", "bbj": "Ghomala'",
	"dag": "Dagbani", "dga": "Southern Dagaare", "ewe": "Ewe", "fat": "Fante", "fon": "Fon", "ful": "Fula",
	"hau": "Hausa", "ibo": "Igbo", "kik": "Kikuyu", "kin": "Kinyarwanda", "kpo": "Ikposo", "lin": "Lingala",
	"lug": "Luganda", "luo": "Dholuo", "mas": "Maasai", "mlg": "Malagasy", "mos": "Mossi", "nya": "Chichewa",
	"nyn": "Runyankore", "orm": "Oromo", "pcm": "Nigerian Pidgin", "sid": "Sidamo", "sna": "Shona",
	"sog": "Lusoga (dataset code)", "swa": "Swahili", "tir": "Tigrinya", "tsn": "Setswana", "twi": "Twi",
	"wal": "Wolaytta", "wol": "Wolof", "xho": "Xhosa", "yor": "Yoruba", "zul": "Zulu",
}

// Languages is the catalogue, sorted by name.
func Languages() []Language {
	by := map[string]*Language{}
	add := func(codes []string, ds string, speech, commercial bool) {
		for _, c := range codes {
			l := by[c]
			if l == nil {
				l = &Language{Code: c, Name: langNames[c]}
				if l.Name == "" {
					l.Name = c
				}
				by[c] = l
			}
			if speech {
				l.Speech = true
			} else {
				l.Text = true
			}
			l.CommercialOK = l.CommercialOK || commercial
			l.Datasets = append(l.Datasets, ds)
		}
	}
	add(waxalASR, "waxal-asr", true, true)
	add(waxalTTS, "waxal-tts", true, true)
	add(mafand, "mafand", false, false)
	out := make([]Language, 0, len(by))
	for _, l := range by {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
