package views_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type translationLabel struct {
	ID      string `xml:"id"`
	Chinese string `xml:"zh-CN"`
	English string `xml:"en-US"`
	Chart   bool   `xml:"-"`
}

func readTranslations(testingContext *testing.T) (map[string]translationLabel, []translationLabel) {
	testingContext.Helper()
	contents, err := os.ReadFile("../static/page/languages.xml")
	if err != nil {
		testingContext.Fatal(err)
	}
	labels := make(map[string]translationLabel)
	if strings.Contains(string(contents), "<application>") {
		labels["application"] = translationLabel{ID: "application"}
	}
	labelPattern := regexp.MustCompile(`(?s)<lang\s+id="([^"]+)"[^>]*>(.*?)</lang>`)
	for _, match := range labelPattern.FindAllStringSubmatch(string(contents), -1) {
		label := translationLabel{ID: match[1]}
		label.Chart = strings.Contains(match[2], "<series>") || strings.Contains(match[2], "<legend>")
		if strings.Contains(match[2], "<zh-CN>") {
			label.Chinese = "present"
		}
		if strings.Contains(match[2], "<en-US>") {
			label.English = "present"
		}
		labels[strings.ToLower(label.ID)] = label
	}
	var replies []translationLabel
	replyBlock := regexp.MustCompile(`(?s)<reply>(.*?)</reply>`).FindStringSubmatch(string(contents))
	if len(replyBlock) == 2 {
		for _, match := range labelPattern.FindAllStringSubmatch(replyBlock[1], -1) {
			label := translationLabel{ID: match[1]}
			if strings.Contains(match[2], "<zh-CN>") {
				label.Chinese = "present"
			}
			if strings.Contains(match[2], "<en-US>") {
				label.English = "present"
			}
			replies = append(replies, label)
		}
	}
	return labels, replies
}

func TestStaticTranslationKeysExist(testingContext *testing.T) {
	labels, _ := readTranslations(testingContext)
	pattern := regexp.MustCompile(`langtag\s*=\s*["']([^"']+)["']`)
	for _, directory := range []string{".", "client", "index", "login", "public"} {
		matches, err := filepath.Glob(filepath.Join(directory, "*.html"))
		if err != nil {
			testingContext.Fatal(err)
		}
		for _, path := range matches {
			contents, err := os.ReadFile(path)
			if err != nil {
				testingContext.Fatal(err)
			}
			for _, match := range pattern.FindAllStringSubmatch(string(contents), -1) {
				key := match[1]
				if strings.ContainsAny(key, "+${") || strings.HasSuffix(key, "-") {
					continue
				}
				if _, ok := labels[strings.ToLower(key)]; !ok {
					testingContext.Errorf("%s uses missing translation %q", path, key)
				}
			}
		}
	}
}

func TestReplyTranslationsAreCompleteAndLowercase(testingContext *testing.T) {
	_, replies := readTranslations(testingContext)
	required := []string{
		"invalidnumericparameter", "addfail", "clientidnotfound", "clientisrequired",
		"hostidnotfound", "tunnelidnotfound", "copysuccess", "copyfailed",
		"anotherrecordwiththesamedomainisalreadyenabledpleasestopitfirst",
		"certificateandkeymustbepastedaspemcontent", "thehostisusedbyanotherclient",
	}
	byKey := make(map[string]translationLabel)
	for _, reply := range replies {
		if reply.ID != strings.ToLower(reply.ID) {
			testingContext.Errorf("reply key %q must be lowercase", reply.ID)
		}
		if reply.Chinese == "" || reply.English == "" {
			testingContext.Errorf("reply key %q lacks a translation", reply.ID)
		}
		byKey[strings.ToLower(reply.ID)] = reply
	}
	for _, key := range required {
		if _, ok := byKey[key]; !ok {
			testingContext.Errorf("missing reply translation %q", key)
		}
	}
}

func TestTranslationLabelsHaveBothLanguages(testingContext *testing.T) {
	labels, _ := readTranslations(testingContext)
	for key, label := range labels {
		if key == "" || key == "application" || label.Chart {
			continue
		}
		if label.Chinese == "" || label.English == "" {
			testingContext.Errorf("translation %q lacks Chinese or English", key)
		}
	}
}

func TestUserFacingChineseMovesToTranslations(testingContext *testing.T) {
	for _, path := range []string{"index/list.html", "client/list.html", "index/add.html", "index/edit.html", "index/hadd.html", "index/hedit.html"} {
		contents, err := os.ReadFile(path)
		if err != nil {
			testingContext.Fatal(err)
		}
		text := regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(string(contents), "")
		for _, line := range strings.Split(text, "\n") {
			code := strings.SplitN(line, "//", 2)[0]
			if strings.Contains(code, "复制成功") || strings.Contains(code, "复制失败") || strings.Contains(code, "开启此功能") || strings.Contains(code, "自动HTTPS") || strings.Contains(code, "请将证书文件") || strings.Contains(code, "请将私钥文件") {
				testingContext.Errorf("%s contains hardcoded Chinese: %s", path, strings.TrimSpace(line))
			}
		}
	}
}

func TestReplyLookupAndFlatpickrLocaleFollowLanguage(testingContext *testing.T) {
	source, err := os.ReadFile("../static/js/language.js")
	if err != nil {
		testingContext.Fatal(err)
	}
	var result struct {
		Reply       string
		ChineseDate string
		EnglishDate string
	}
	runAjaxSessionJavaScript(testingContext, string(source), `
const element = {off: () => element, on: () => element, ready: () => {}};
const jquery = () => element;
jquery.fn = {};
jquery.type = value => value === undefined ? 'undefined' : typeof value;
const sandbox = {jQuery: jquery, $: jquery, document: {}, window: {}};
vm.runInNewContext(source, sandbox);
sandbox.languages = {current: 'zh-CN', default: 'en-US', content: {reply: {
    'thenumberoftunnelsexceedsthelimit': {'zh-CN': '隧道数量超过限制', 'en-US': 'Tunnel limit exceeded'}
}}};
const reply = sandbox.langreply('The number of tunnels exceeds the limit');
sandbox.languages.current = 'zh-CN';
const chineseDate = sandbox.npsFlatpickrLocale();
sandbox.languages.current = 'en-US';
const englishDate = sandbox.npsFlatpickrLocale();
process.stdout.write(JSON.stringify({reply, chineseDate, englishDate}));
`, &result)
	if result.Reply != "隧道数量超过限制" || result.ChineseDate != "zh" || result.EnglishDate != "default" {
		testingContext.Fatalf("unexpected language behavior: %+v", result)
	}
}

func TestDatePickersUseSelectedLanguage(testingContext *testing.T) {
	for _, path := range []string{"client/add.html", "client/edit.html"} {
		contents, err := os.ReadFile(path)
		if err != nil {
			testingContext.Fatal(err)
		}
		if !strings.Contains(string(contents), "npsFlatpickrLocale()") {
			testingContext.Errorf("%s does not use the selected language for flatpickr", path)
		}
	}
}
