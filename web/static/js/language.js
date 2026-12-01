(function ($) {

	function xml2json(Xml) {
		var tempvalue, tempJson = {};
		$(Xml).each(function() {
			var tagName = ($(this).attr('id') || this.tagName);
			tempvalue = (this.childElementCount == 0) ? this.textContent : xml2json($(this).children());
			switch ($.type(tempJson[tagName])) {
				case 'undefined':
					tempJson[tagName] = tempvalue;
					break;
				case 'object':
					tempJson[tagName] = Array(tempJson[tagName]);
				case 'array':
					tempJson[tagName].push(tempvalue);
			}
		});
		return tempJson;
	}

	function setCookie (c_name, value, expiredays) {
		var exdate = new Date();
		exdate.setDate(exdate.getDate() + expiredays);
		document.cookie = c_name + '=' + escape(value) + ((expiredays == null) ? '' : ';expires=' + exdate.toGMTString())+ '; path='+window.nps.web_base_url+'/;';
	}

	function getCookie (c_name) {
		if (document.cookie.length > 0) {
			c_start = document.cookie.indexOf(c_name + '=');
			if (c_start != -1) {
				c_start = c_start + c_name.length + 1;
				c_end = document.cookie.indexOf(';', c_start);
				if (c_end == -1) c_end = document.cookie.length;
				return unescape(document.cookie.substring(c_start, c_end));
			}
		}
		return null;
	}

	function setchartlang (langobj,chartobj) {
		if ( $.type (langobj) == 'string' ) return langobj;
		if ( $.type (langobj) == 'chartobj' ) return false;
		var flag = true;
		for (key in langobj) {
			var item = key;
			children = (chartobj.hasOwnProperty(item)) ? setchartlang (langobj[item],chartobj[item]) : setchartlang (langobj[item],undefined);
			switch ($.type(children)) {
				case 'string':
					if ($.type(chartobj[item]) != 'string' ) continue;
				case 'object':
					chartobj[item] = (children['value'] || children);
				default:
					flag = false;
			}
		}
		if (flag) { return {'value':(langobj[languages['current']] || langobj[languages['default']] || 'N/A')}}
	}

	// Match a browser language (e.g. "zh", "zh-TW", "en-GB") to an available
	// menu language key (e.g. "zh-CN", "en-US"). Exact match wins, then the
	// primary subtag (before the first "-"). Returns null when nothing matches
	// so the caller can fall back to the default language.
	function normalizeLang (lang) {
		if (!lang) return null;
		var lower = ('' + lang).toLowerCase();
		var primary = lower.split('-')[0];
		var fallback = null;
		for (var key in languages['menu']) {
			var k = key.toLowerCase();
			if (k === lower) return key;
			if (fallback == null && k.split('-')[0] === primary) fallback = key;
		}
		return fallback;
	}

	$.fn.cloudLang = function () {
		$.ajax({
			type: 'GET',
			url: window.nps.web_base_url + '/static/page/languages.xml?v=' + window.nps.version,
			dataType: 'xml',
			success: function (xml) {
				languages['content'] = xml2json($(xml).children())['content'];
				languages['menu'] = languages['content']['languages'];
				languages['default'] = languages['content']['default'];
				languages['navigator'] = (getCookie ('lang') || normalizeLang(navigator.language || navigator.browserLanguage) || languages['default']);
				for(var key in languages['menu']){
					$('#languagemenu').next().append('<li lang="' + key + '"><a><img src="' + window.nps.web_base_url + '/static/img/flag/' + key + '.png"> ' + languages['menu'][key] +'</a></li>');
					if ( key == languages['navigator'] ) languages['current'] = key;
				}
				$('#languagemenu').attr('lang',(languages['current'] || languages['default']));
				$('body').setLang ('');
			}
		});
	};

	$.fn.setLang = function (dom, persistLang) {
		languages['current'] = $('#languagemenu').attr('lang');
		if ( dom == '' ) {
			$('#languagemenu span').text(' ' + languages['menu'][languages['current']]);
			if (persistLang && languages['current'] != getCookie('lang')) setCookie('lang', languages['current'], 36500);
			if($("#table").length>0) $('#table').bootstrapTable('refreshOptions', { 'locale': languages['current']});
		}
		$.each($(dom + ' [langtag]'), function (i, item) {
			var index = $(item).attr('langtag');
			string = languages['content'][index.toLowerCase()];
			switch ($.type(string)) {
				case 'string':
					break;
				case 'array':
					string = string[Math.floor((Math.random()*string.length))];
				case 'object':
					string = (string[languages['current']] || string[languages['default']] || null);
					break;
				default:
					string = 'Missing language string "' + index + '"';
					$(item).css('background-color','#ffeeba');
			}
			if($.type($(item).attr('placeholder')) == 'undefined') {
				$(item).text(string);
			} else {
				$(item).attr('placeholder', string);
			}
		});

		if ( !$.isEmptyObject(chartdatas) ) {
			setchartlang(languages['content']['charts'],chartdatas);
			for(var key in chartdatas){
				if ($('#'+key).length == 0) continue;
				if($.type(chartdatas[key]) == 'object')
				charts[key] = echarts.init(document.getElementById(key));
				charts[key].setOption(chartdatas[key], true);
			}
		}
		if (dom == '' && typeof npsApplyFlatpickrLocale === 'function') npsApplyFlatpickrLocale();
	}

})(jQuery);

$(document).off('ajaxError.npsSession').on('ajaxError.npsSession', function (event, xhr) {
    if (xhr.status !== 401) return;
    var response = xhr.responseJSON;
    if (!response && xhr.responseText) {
        try {
            response = JSON.parse(xhr.responseText);
        } catch (parseError) {
            response = null;
        }
    }
    var loginUrl = response && typeof response.login_url === 'string' ? response.login_url : '';
    if (!loginUrl) {
        var baseUrl = (window.nps && window.nps.web_base_url) || '';
        loginUrl = baseUrl.replace(/\/+$/, '') + '/login/index';
    }
    window.location.href = loginUrl;
});

$(document).ready(function () {
	$('body').cloudLang();
	$('body').on('click','li[lang]',function(){
		$('#languagemenu').attr('lang',$(this).attr('lang'));
		$('body').setLang ('', true);
	});
	$('body').on('input change', '[data-required="true"]', function () {
		$(this).removeClass('is-invalid');
	});
});

var languages = {};
var charts = {};
var chartdatas = {};

function langreply(langstr) {
    if (!languages || !languages['content'] || !languages['content']['reply']) return langstr;
    var langobj = languages['content']['reply'][langstr.replace(/[\s,\.\?]*/g,"").toLowerCase()];
    if ($.type(langobj) == 'undefined') return langstr
    langobj = (langobj[languages['current']] || langobj[languages['default']] || langstr);
    return langobj
}

function npsCurrentLanguage() {
    var current = languages && languages.current;
    if (!current) current = $('#languagemenu').attr('lang');
    return current || 'en-US';
}

function npsFlatpickrLocale() {
    return npsCurrentLanguage().toLowerCase().indexOf('zh') === 0 ? 'zh' : 'default';
}

function npsApplyFlatpickrLocale() {
    if (typeof flatpickr === 'undefined') return;
    var locale = npsFlatpickrLocale();
    $('.flatpickr-expire').each(function () {
        if (this._flatpickr) this._flatpickr.set('locale', locale);
    });
}

function validateRequiredFields(formSelector) {
    var $form = $(formSelector || 'form').first();
    if ($form.length === 0) return true;

    var $fields = $form.find('[data-required="true"]').filter(':visible');
    $fields.removeClass('is-invalid');

    var $invalid = $fields.filter(function () {
        return $.trim($(this).val()) === '';
    });
    if ($invalid.length === 0) return true;

    $invalid.addClass('is-invalid');
    var msg = 'Please fill in the required fields';
    if (languages && languages['content'] && languages['content']['info-requiredfields']) {
        var requiredMsg = languages['content']['info-requiredfields'];
        msg = requiredMsg[languages['current']] || requiredMsg[languages['default']] || msg;
    }
    toastr.error(msg);
    $invalid.first().focus();
    return false;
}

var nps_submitting = false;
var nps_batch_submitting = false;
function npsConfirmMessage(action, url) {
    var clientDeletion = action === 'delete' && /\/client\/del(?:\?|$)/.test(url);
    var key = clientDeletion ? 'deleteclient' : action;
    var messages = languages && languages.content && languages.content.confirm;
    var translation = messages && messages[key];
    return translation && (translation[languages.current] || translation[languages.default])
        || (clientDeletion ? 'Delete clients and all their tunnels and domains?' : 'Are you sure you want to ' + action + ' it?');
}
function submitform(action, url, postdata, returnURL, button, onSuccess) {
    if (nps_submitting) return;
    var listOperation = ['start', 'stop', 'delete', 'copy'].indexOf(action) !== -1;
    if (!listOperation && ['add', 'edit', 'global'].indexOf(action) === -1) return;
    if ((action === 'add' || action === 'edit') && !validateRequiredFields('form')) return;
    if (listOperation) {
        if (!confirm(npsConfirmMessage(action, url))) return;
    }
    var control = $(button || document.activeElement).filter('button, a, input[type="submit"], input[type="button"]');
    var wasDisabled = control.prop('disabled') || false;
    nps_submitting = true;
    control.prop('disabled', true).addClass('disabled').attr('aria-busy', 'true');
    control.prepend('<i class="fa fa-spinner fa-spin mr-1" data-nps-loading="true" aria-hidden="true"></i>');
    $.ajax({
        type: 'POST',
        url: url,
        data: postdata,
        dataType: 'json',
        success: function (response) {
            if (!response || !response.status) {
                toastr.error(langreply(response && response.msg || 'Operation failed'));
                return;
            }
            toastr.success(langreply(response.msg || 'Saved successfully'));
            if (typeof onSuccess === 'function' && onSuccess(response) === false) return;
            if (listOperation) {
                if ($('#table').length) $('#table').bootstrapTable('refresh');
            } else if (action !== 'global') {
                var baseUrl = (window.nps && window.nps.web_base_url || '').replace(/\/+$/, '');
                var fallbackURL = baseUrl + (url.indexOf('/client/') !== -1 ? '/client/list'
                    : url.indexOf('host') !== -1 ? '/index/hostlist' : '/index/all');
                window.location.href = returnURL || fallbackURL;
            }
        },
        error: function (xhr) {
            if (xhr.status === 401) return;
            toastr.error(langreply(xhr.responseJSON && xhr.responseJSON.msg || 'Request failed'));
        },
        complete: function () {
            nps_submitting = false;
            control.prop('disabled', wasDisabled).removeClass('disabled').removeAttr('aria-busy');
            control.find('[data-nps-loading]').remove();
        }
    });
}

function npsAddressHTML(value) {
    return String(value).replace(/[&<>"']/g, function (character) {
        return {'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[character];
    });
}

function npsEndpoint(host, port) {
    host = String(host);
    if (host.indexOf(':') !== -1 && host.charAt(0) !== '[') host = '[' + host + ']';
    return host + (port ? ':' + port : '');
}

function npsAddressLink(scheme, address) {
    return '<a href="' + npsAddressHTML(scheme + '://' + address) + '" target="_blank" rel="noopener noreferrer">' + npsAddressHTML(address) + '</a>';
}

function npsTunnelAddress(row, serverHost) {
    if (row.Mode === 'secret' || row.Mode === 'p2p' || !row.Port) return '-';
    var address = npsEndpoint(serverHost, row.Port);
    return row.Mode === 'file' ? npsAddressLink('http', address) : npsAddressHTML(address);
}

function npsHostAddress(row, httpPort, httpsPort) {
    if (row.Host.indexOf('*') !== -1) return npsAddressHTML(row.Host);
    function link(scheme, port) {
        if (!port) return '';
        var defaultPort = scheme === 'https' ? '443' : '80';
        return npsAddressLink(scheme, npsEndpoint(row.Host, String(port) === defaultPort ? '' : port));
    }
    if (row.Scheme === 'all') return [link('http', httpPort), link('https', httpsPort)].filter(Boolean).join('<br>');
    return row.Scheme === 'https' ? link('https', httpsPort) : link('http', httpPort);
}

function changeunit(limit) {
    var size = "";
    if (limit < 0.1 * 1024) {
        size = limit.toFixed(2) + "B";
    } else if (limit < 0.1 * 1024 * 1024) {
        size = (limit / 1024).toFixed(2) + "KB";
    } else if (limit < 0.1 * 1024 * 1024 * 1024) {
        size = (limit / (1024 * 1024)).toFixed(2) + "MB";
    } else {
        size = (limit / (1024 * 1024 * 1024)).toFixed(2) + "GB";
    }

    var sizeStr = size + "";
    var index = sizeStr.indexOf(".");
    var dou = sizeStr.substr(index + 1, 2);
    if (dou == "00") {
        return sizeStr.substring(0, index) + sizeStr.substr(index + 3, 2);
    }
    return size;
}

function batchDelete(url) {
    if (nps_batch_submitting) return;
    var rows = $('#table').bootstrapTable('getSelections');
    if (rows.length === 0) {
        toastr.error(languages && languages['content'] && languages['content']['confirm'] && languages['content']['confirm']['noselected']
            ? (languages['content']['confirm']['noselected'][languages['current']] || languages['content']['confirm']['noselected'][languages['default']] || 'Please select items to delete.')
            : 'Please select items to delete.');
        return;
    }
    if (!confirm(npsConfirmMessage('delete', url) + ' (' + rows.length + ')')) return;
    nps_batch_submitting = true;
    var ids = [];
    for (var i = 0; i < rows.length; i++) {
        ids.push(rows[i].Id);
    }
    var idx = 0;
    var succeeded = 0;
    var failed = [];
    function next() {
        if (idx >= ids.length) {
            nps_batch_submitting = false;
            var summary = langreply('Succeeded') + ': ' + succeeded + ', ' + langreply('Failed') + ': ' + failed.length;
            if (failed.length) toastr.error(summary + ' (ID: ' + failed.join(', ') + ')');
            else toastr.success(summary);
            $('#table').bootstrapTable('refresh');
            return;
        }
        $.ajax({
            type: "POST",
            url: url,
            data: { id: ids[idx] },
            success: function (res) {
                if (res && res.status == 1) succeeded++;
                else failed.push(ids[idx]);
                idx++;
                next();
            },
            error: function (xhr) {
                if (xhr && xhr.status === 401) {
                    nps_batch_submitting = false;
                    return;
                }
                failed.push(ids[idx]);
                idx++;
                next();
            }
        });
    }
    next();
}
