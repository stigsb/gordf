package langtag_test

import (
	"fmt"

	"github.com/stigsb/gordf/langtag"
)

func ExampleParse() {
	tag, err := langtag.Parse("zh-yue-Hant-HK-x-private")
	if err != nil {
		panic(err)
	}
	script, _ := tag.Script()
	region, _ := tag.Region()
	private, _ := tag.PrivateUse()
	fmt.Println(tag.FullLanguage(), script, region, private)
	// Output: zh-yue Hant HK x-private
}

func ExampleParseAndNormalize() {
	tag, err := langtag.ParseAndNormalize("SL-AFB-lATN-005-nEdis")
	if err != nil {
		panic(err)
	}
	fmt.Println(tag)
	// Output: sl-afb-Latn-005-nedis
}
