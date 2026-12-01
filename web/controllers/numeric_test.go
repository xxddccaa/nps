package controllers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"ehang.io/nps/web/controllers"
	"github.com/astaxie/beego"
	beegocontext "github.com/astaxie/beego/context"
)

func evaluateNumericParameter(testingContext *testing.T, key, raw string, missing bool, defaults ...int) (int, bool, *httptest.ResponseRecorder) {
	testingContext.Helper()
	form := url.Values{}
	if !missing {
		form.Set(key, raw)
	}
	request := httptest.NewRequest(http.MethodPost, "/numeric", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	requestContext := beegocontext.NewContext()
	requestContext.Reset(recorder, request)
	controller := &controllers.BaseController{}
	controller.Init(requestContext, "BaseController", "GetIntNoErr", nil)
	var value int
	var returned bool
	var recovered interface{}
	func() {
		defer func() { recovered = recover() }()
		value = controller.GetIntNoErr(key, defaults...)
		returned = true
	}()
	if recovered != nil && recovered != beego.ErrAbort {
		testingContext.Fatalf("unexpected panic: %v", recovered)
	}
	return value, returned, recorder
}

func TestGetIntNoErrPreservesValidValues(testingContext *testing.T) {
	maxInt := int(^uint(0) >> 1)
	maxFlow := int64(^uint64(0)>>1) / (1024 * 1024)
	allowedFlow := maxInt
	if int64(allowedFlow) > maxFlow {
		allowedFlow = int(maxFlow)
	}
	for _, testCase := range []struct {
		Name, Key, Raw string
		Missing        bool
		Defaults       []int
		Expected       int
	}{
		{"missing-zero", "limit", "", true, nil, 0},
		{"empty-zero", "limit", "", false, nil, 0},
		{"missing-default", "limit", "", true, []int{17}, 17},
		{"empty-default", "limit", "", false, []int{17}, 17},
		{"first-default", "limit", "", true, []int{17, 23}, 17},
		{"explicit-zero", "limit", "0", false, []int{17}, 0},
		{"explicit-positive", "limit", "7", false, []int{17}, 7},
		{"signed-positive", "port", "+7", false, nil, 7},
		{"signed-zero", "rate_limit", "-0", false, nil, 0},
		{"negative-id", "id", "-1", false, nil, -1},
		{"negative-client-id", "client_id", "-1", false, nil, -1},
		{"minimum-id", "id", strconv.Itoa(-maxInt - 1), false, nil, -maxInt - 1},
		{"maximum-id", "id", strconv.Itoa(maxInt), false, nil, maxInt},
		{"negative-id-default", "client_id", "", true, []int{-1}, -1},
		{"negative-timestamp", "timestamp", "-1", false, nil, -1},
		{"rate-boundary", "rate_limit", strconv.Itoa(maxInt / 1024), false, nil, maxInt / 1024},
		{"flow-boundary", "flow_limit", strconv.Itoa(allowedFlow), false, nil, allowedFlow},
		{"inlet-boundary", "flow_inlet", strconv.Itoa(maxInt), false, nil, maxInt},
		{"export-boundary", "flow_export", strconv.Itoa(maxInt), false, nil, maxInt},
	} {
		testingContext.Run(testCase.Name, func(testingContext *testing.T) {
			value, returned, recorder := evaluateNumericParameter(testingContext, testCase.Key, testCase.Raw, testCase.Missing, testCase.Defaults...)
			if !returned || value != testCase.Expected || recorder.Code != http.StatusOK || recorder.Body.Len() != 0 {
				testingContext.Errorf("value=%d, returned=%v, HTTP=%d, body=%q; want %d without response", value, returned, recorder.Code, recorder.Body.String(), testCase.Expected)
			}
		})
	}
	for _, key := range []string{"quota", "max_conn", "max_tunnel", "rate_limit", "flow_limit", "port", "offset", "limit", "flow_inlet", "flow_export"} {
		for _, raw := range []string{"0", "7"} {
			testingContext.Run(key+"-"+raw, func(testingContext *testing.T) {
				value, returned, recorder := evaluateNumericParameter(testingContext, key, raw, false)
				expected, _ := strconv.Atoi(raw)
				if !returned || value != expected || recorder.Code != http.StatusOK {
					testingContext.Errorf("valid %s=%s rejected: value=%d, returned=%v, HTTP=%d", key, raw, value, returned, recorder.Code)
				}
			})
		}
	}
}

func TestGetIntNoErrRejectsInvalidNumbers(testingContext *testing.T) {
	maxInt := int(^uint(0) >> 1)
	intOverflow := strconv.FormatUint(uint64(maxInt)+1, 10)
	testCases := []struct{ Name, Key, Raw string }{
		{"text", "max_conn", "invalid"},
		{"leading-space", "limit", " 7"},
		{"trailing-space", "limit", "7 "},
		{"fraction", "rate_limit", "1.5"},
		{"exponent", "flow_limit", "1e3"},
		{"sign-only", "id", "+"},
		{"integer-overflow", "id", intOverflow},
		{"negative-integer-overflow", "client_id", "-" + strconv.FormatUint(uint64(maxInt)+2, 10)},
		{"very-long-overflow", "max_conn", strings.Repeat("9", 1000)},
		{"invalid-with-default", "limit", "invalid"},
		{"rate-scaling-overflow", "rate_limit", strconv.Itoa(maxInt/1024 + 1)},
		{"flow-scaling-overflow", "flow_limit", strconv.FormatInt(int64(^uint64(0)>>1)/(1024*1024)+1, 10)},
		{"inlet-overflow", "flow_inlet", intOverflow},
		{"export-overflow", "flow_export", intOverflow},
	}
	for _, key := range []string{"quota", "max_conn", "max_tunnel", "rate_limit", "flow_limit", "port", "offset", "limit", "flow_inlet", "flow_export"} {
		testCases = append(testCases, struct{ Name, Key, Raw string }{"negative-" + key, key, "-1"})
	}
	for _, testCase := range testCases {
		testingContext.Run(testCase.Name, func(testingContext *testing.T) {
			value, returned, recorder := evaluateNumericParameter(testingContext, testCase.Key, testCase.Raw, false, 17)
			if returned || recorder.Code != http.StatusBadRequest {
				testingContext.Fatalf("invalid %s returned=%v, value=%d, HTTP=%d; want ErrAbort and HTTP 400", testCase.Key, returned, value, recorder.Code)
			}
			var response struct {
				Status *int   `json:"status"`
				Msg    string `json:"msg"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				testingContext.Fatalf("invalid failure JSON: %v: %q", err, recorder.Body.String())
			}
			if response.Status == nil || *response.Status != 0 || !strings.Contains(response.Msg, testCase.Key) || !strings.HasPrefix(recorder.Header().Get("Content-Type"), "application/json") {
				testingContext.Errorf("invalid error response: %+v, Content-Type=%q", response, recorder.Header().Get("Content-Type"))
			}
		})
	}
}
