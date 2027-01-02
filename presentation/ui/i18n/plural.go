package i18n

import (
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"

	"github.com/trogonengine/trogon/presentation/text/locale"
)

// PluralCategory represents a CLDR plural category.
type PluralCategory uint8

const (
	// PluralOther is the default/fallback category.
	PluralOther PluralCategory = PluralCategory(plural.Other)

	// PluralZero is used for zero quantity in languages that distinguish it (e.g., Arabic).
	PluralZero PluralCategory = PluralCategory(plural.Zero)

	// PluralOne is used for singular quantity.
	PluralOne PluralCategory = PluralCategory(plural.One)

	// PluralTwo is used for dual quantity in languages that distinguish it (e.g., Arabic).
	PluralTwo PluralCategory = PluralCategory(plural.Two)

	// PluralFew is used for a small quantity in languages with this distinction (e.g., Russian 2-4).
	PluralFew PluralCategory = PluralCategory(plural.Few)

	// PluralMany is used for a large quantity in languages with this distinction (e.g., Russian 5-20).
	PluralMany PluralCategory = PluralCategory(plural.Many)
)

// PluralForms holds message strings for each CLDR plural category.
//
// Not all categories are used by every language. For example, English only
// uses One and Other, while Arabic uses all six categories. When a category
// is not set (empty string), the translator falls back to Other.
//
// Example (English):
//
//	PluralForms{One: "%d item", Other: "%d items"}
//
// Example (Russian):
//
//	PluralForms{
//	    One:   "%d файл",    // 1, 21, 31...
//	    Few:   "%d файла",   // 2-4, 22-24...
//	    Many:  "%d файлов",  // 5-20, 25-30...
//	    Other: "%d файлов",  // fallback
//	}
type PluralForms struct {
	// Zero form (used in Arabic for 0).
	Zero string

	// One form (singular).
	One string

	// Two form (dual, used in Arabic for 2).
	Two string

	// Few form (e.g., Russian 2-4).
	Few string

	// Many form (e.g., Russian 5-20).
	Many string

	// Other form (default fallback).
	Other string
}

// Get returns the message string for the given plural category.
//
// If the requested category has an empty string, falls back to Other.
func (p PluralForms) Get(cat PluralCategory) string {
	var s string

	switch cat {
	case PluralZero:
		s = p.Zero
	case PluralOne:
		s = p.One
	case PluralTwo:
		s = p.Two
	case PluralFew:
		s = p.Few
	case PluralMany:
		s = p.Many
	case PluralOther:
		s = p.Other
	}

	if s == "" {
		return p.Other
	}

	return s
}

// PluralRule is a function that returns the plural category for a given count.
//
// Languages have different rules for determining which plural form to use.
// Translator.SetPluralRule overrides the default for one language.
type PluralRule func(count int) PluralCategory

// PluralRuleEnglish selects the English cardinal form.
func PluralRuleEnglish(count int) PluralCategory {
	return PluralCategory(locale.Cardinal(language.English, count))
}

// PluralRuleRussian selects the Russian cardinal form.
func PluralRuleRussian(count int) PluralCategory {
	return PluralCategory(locale.Cardinal(language.Russian, count))
}

// PluralRuleArabic selects the Arabic cardinal form.
func PluralRuleArabic(count int) PluralCategory {
	return PluralCategory(locale.Cardinal(language.Arabic, count))
}

// PluralRuleFrench selects the French cardinal form.
func PluralRuleFrench(count int) PluralCategory {
	return PluralCategory(locale.Cardinal(language.French, count))
}

// PluralRuleJapanese selects the Japanese cardinal form.
func PluralRuleJapanese(count int) PluralCategory {
	return PluralCategory(locale.Cardinal(language.Japanese, count))
}

// PluralRulePolish selects the Polish cardinal form.
func PluralRulePolish(count int) PluralCategory {
	return PluralCategory(locale.Cardinal(language.Polish, count))
}
