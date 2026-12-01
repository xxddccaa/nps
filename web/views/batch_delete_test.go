package views_test

import (
	"os"
	"strings"
	"testing"
)

func TestBatchDeletionReportsFailuresWithoutLosingListState(testingContext *testing.T) {
	source, err := os.ReadFile("../static/js/language.js")
	if err != nil {
		testingContext.Fatal(err)
	}
	var results []struct {
		Name, Confirmation, Message          string
		Requests, Refreshes, Reloads, Alerts int
		Busy                                 bool
	}
	runAjaxSessionJavaScript(testingContext, string(source), `
const results = ['mixed', 'unauthorized', 'empty'].map(name => {
    const requests = [], confirmations = [], messages = [];
    let refreshes = 0, reloads = 0, alerts = 0;
    const rows = name === 'empty' ? [] : [{Id: 11}, {Id: 22}, {Id: 33}];
    const table = {bootstrapTable: method => {
        if (method === 'getSelections') return rows;
        if (method === 'refresh') refreshes++;
    }};
    const element = {off: () => element, on: () => element, ready: () => {}};
    const jquery = selector => selector === '#table' ? table : element;
    jquery.fn = {};
    jquery.type = value => typeof value;
    jquery.ajax = request => requests.push(request);
    const sandbox = {$: jquery, jQuery: jquery, document: {location: {reload: () => reloads++}}, window: {},
        confirm: message => {confirmations.push(message); return true;}, alert: () => alerts++,
        toastr: {success: message => messages.push(message), error: message => messages.push(message)}};
    vm.runInNewContext(source, sandbox);
    sandbox.languages = {current: 'en-US', default: 'en-US', content: {confirm: {
        deleteclient: {'en-US': 'Deletes clients and all their tunnels and domains.'},
        delete: {'en-US': 'Delete?'}, noselected: {'en-US': 'Select items.'}
    }}};
    sandbox.batchDelete('/nps/client/del');
    sandbox.batchDelete('/nps/client/del');
    if (requests[0]) {
        if (name === 'unauthorized') requests[0].error({status: 401});
        else {
            requests[0].success({status: 1});
            requests[1].success({status: 0});
            requests[2].error({status: 500});
        }
    }
    return {name, confirmation: confirmations[0] || '', message: messages.join('; '),
        requests: requests.length, refreshes, reloads, alerts, busy: sandbox.nps_batch_submitting};
});
process.stdout.write(JSON.stringify(results));
`, &results)
	for _, result := range results {
		testingContext.Run(result.Name, func(testingContext *testing.T) {
			if result.Busy || result.Reloads != 0 || result.Alerts != 0 {
				testingContext.Fatalf("invalid batch lifecycle: %+v", result)
			}
			if result.Name == "mixed" {
				if result.Requests != 3 || result.Refreshes != 1 || !strings.Contains(result.Confirmation, "tunnels and domains") || !strings.Contains(result.Message, "22, 33") || !strings.Contains(result.Message, "1") {
					testingContext.Fatalf("batch did not report partial failure: %+v", result)
				}
			} else if result.Name == "unauthorized" && (result.Requests != 1 || result.Message != "") {
				testingContext.Fatalf("expired session should stop the batch: %+v", result)
			} else if result.Name == "empty" && (result.Requests != 0 || result.Message == "") {
				testingContext.Fatalf("empty selection should report feedback: %+v", result)
			}
		})
	}
}

func TestClientDeletionConfirmationMentionsDependentRecords(testingContext *testing.T) {
	contents, err := os.ReadFile("../static/page/languages.xml")
	if err != nil {
		testingContext.Fatal(err)
	}
	if !strings.Contains(string(contents), `id="deleteclient"`) || !strings.Contains(string(contents), "tunnels and domains") || !strings.Contains(string(contents), "隧道和域名") {
		testingContext.Fatal("client deletion lacks a translated cascade warning")
	}
}
