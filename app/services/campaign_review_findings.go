package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

const campaignReviewFindingsContract = "campaign-review-ai-findings-v1"

type campaignReviewFindingsWire struct {
	ContractVersion *string `json:"contract_version"`
	Detections      *[]struct {
		Code     *string `json:"code"`
		Matched  *bool   `json:"matched"`
		Evidence *string `json:"evidence"`
	} `json:"detections"`
	Brands *struct {
		Mentioned           *[]string `json:"mentioned"`
		DestinationBrands   *[]string `json:"destination_brands"`
		RelationshipUnknown *bool     `json:"relationship_unknown"`
	} `json:"brands"`
	Explanation *string `json:"explanation"`
}

// parseCampaignReviewFindings validates the model's observations without making
// a scoring or approval decision. Inputs are the exact text sent to the model.
func parseCampaignReviewFindings(raw []byte, message string, destination *string, maxExplanationChars int) (*models.CampaignReviewAIFindings, error) {
	invalid := func(reason string) (*models.CampaignReviewAIFindings, error) {
		return nil, fmt.Errorf("%w: %s", ErrCampaignReviewResponseInvalid, reason)
	}
	if !utf8.Valid(raw) || !campaignReviewUniqueJSONKeys(raw, true) {
		return invalid("duplicate or malformed JSON fields")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var wire campaignReviewFindingsWire
	if err := decoder.Decode(&wire); err != nil {
		return invalid("malformed findings")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return invalid("trailing findings data")
	}
	if wire.ContractVersion == nil || *wire.ContractVersion != campaignReviewFindingsContract || wire.Detections == nil || len(*wire.Detections) != 3 || wire.Brands == nil || wire.Brands.Mentioned == nil || wire.Brands.DestinationBrands == nil || wire.Brands.RelationshipUnknown == nil || wire.Explanation == nil {
		return invalid("missing required findings fields")
	}
	if strings.TrimSpace(*wire.Explanation) == "" || maxExplanationChars <= 0 || utf8.RuneCountInString(*wire.Explanation) > maxExplanationChars {
		return invalid("invalid findings explanation")
	}
	hasPersian := false
	for _, r := range *wire.Explanation {
		if unicode.In(r, unicode.Arabic) && unicode.IsLetter(r) {
			hasPersian = true
			break
		}
	}
	if !hasPersian {
		return invalid("explanation must contain Persian text")
	}
	result := &models.CampaignReviewAIFindings{ContractVersion: *wire.ContractVersion, Explanation: *wire.Explanation}
	for i, d := range *wire.Detections {
		code := []string{"A01", "A02", "A03"}[i]
		if d.Code == nil || *d.Code != code || d.Matched == nil || d.Evidence == nil {
			return invalid("invalid detections")
		}
		if *d.Matched {
			if !campaignReviewVisibleEvidence(*d.Evidence) || (!strings.Contains(message, *d.Evidence) && (destination == nil || !strings.Contains(*destination, *d.Evidence))) {
				return invalid("invalid detection evidence")
			}
			if !strings.Contains(*wire.Explanation, code) {
				return invalid("explanation omits matched rule")
			}
		} else if *d.Evidence != "" {
			return invalid("unmatched rule has evidence")
		}
		result.Detections = append(result.Detections, models.CampaignReviewAIDetection{Code: code, Matched: *d.Matched, Evidence: *d.Evidence})
	}
	anyMatch := false
	for _, detection := range result.Detections {
		anyMatch = anyMatch || detection.Matched
	}
	explanation := strings.ToLower(*wire.Explanation)
	if anyMatch {
		for _, denial := range []string{"هیچ تخلف", "هیچ مورد", "موردی شناسایی نشد", "بدون تخلف", "no violation", "no match", "nothing detected"} {
			if strings.Contains(explanation, denial) {
				return invalid("explanation contradicts matched rules")
			}
		}
	} else {
		negative := false
		for _, term := range []string{"نیست", "ندارد", "نشد", "نشده", "فاقد", "بدون", "هیچ", "no ", "not ", "غیرسیاسی", "غیر سیاسی"} {
			negative = negative || strings.Contains(explanation, term)
		}
		if !negative && (strings.Contains(explanation, "سیاسی") || strings.Contains(explanation, "حاوی محتوای جنسی") || strings.Contains(explanation, "contains political") || strings.Contains(explanation, "contains profanity")) {
			return invalid("explanation contradicts clear rules")
		}
	}
	seen := map[string]bool{}
	for _, brand := range *wire.Brands.Mentioned {
		if strings.TrimSpace(brand) == "" || !strings.Contains(message, brand) || seen[brand] {
			return invalid("invalid mentioned brand")
		}
		seen[brand] = true
	}
	related := map[string]bool{}
	for _, brand := range *wire.Brands.DestinationBrands {
		if !seen[brand] || related[brand] {
			return invalid("invalid destination brand")
		}
		related[brand] = true
	}
	hasDestination := destination != nil && strings.TrimSpace(*destination) != ""
	if !hasDestination && (len(related) > 0 || *wire.Brands.RelationshipUnknown) {
		return invalid("relationship without destination")
	}
	result.Brands = models.CampaignReviewAIBrands{Mentioned: *wire.Brands.Mentioned, DestinationBrands: *wire.Brands.DestinationBrands, RelationshipUnknown: *wire.Brands.RelationshipUnknown}
	return result, nil
}

// campaignReviewUniqueJSONKeys rejects ambiguous objects before decoding.
func campaignReviewUniqueJSONKeys(raw []byte, strictKeys bool) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	var value func() bool
	value = func() bool {
		token, err := d.Token()
		if err != nil {
			return false
		}
		delimiter, ok := token.(json.Delim)
		if !ok {
			return true
		}
		switch delimiter {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				keyToken, err := d.Token()
				if err != nil {
					return false
				}
				key, ok := keyToken.(string)
				if !ok || (strictKeys && key != strings.ToLower(key)) || seen[key] {
					return false
				}
				seen[key] = true
				if !value() {
					return false
				}
			}
			end, err := d.Token()
			return err == nil && end == json.Delim('}')
		case '[':
			for d.More() {
				if !value() {
					return false
				}
			}
			end, err := d.Token()
			return err == nil && end == json.Delim(']')
		default:
			return false
		}
	}
	if !value() {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

func campaignReviewVisibleEvidence(evidence string) bool {
	for _, r := range evidence {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSymbol(r) {
			return true
		}
	}
	return false
}
