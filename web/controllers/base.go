package controllers

import (
	"html"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ehang.io/nps/bridge"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/file"
	"ehang.io/nps/lib/version"
	"ehang.io/nps/server"
	"github.com/astaxie/beego"
)

type BaseController struct {
	beego.Controller
	controllerName string
	actionName     string
}

// 初始化参数
func (s *BaseController) Prepare() {
	secureSessionCookies(s.Ctx.ResponseWriter.Header())
	s.Data["web_base_url"] = beego.AppConfig.String("web_base_url")
	controllerName, actionName := s.GetControllerAndAction()
	s.controllerName = strings.ToLower(controllerName[0 : len(controllerName)-10])
	s.actionName = strings.ToLower(actionName)
	// web api verify
	// param 1 is md5(authKey+Current timestamp)
	// param 2 is timestamp (It's limited to 20 seconds.)
	md5Key := s.getEscapeString("auth_key")
	timestamp := s.GetIntNoErr("timestamp")
	configKey := beego.AppConfig.String("auth_key")
	if configKey == "" {
		configKey = crypt.GetRandomString(64)
	}
	timeNowUnix := time.Now().Unix()
	apiAuth := md5Key != "" && (math.Abs(float64(timeNowUnix-int64(timestamp))) <= 20) && (crypt.Md5(configKey+strconv.Itoa(timestamp)) == md5Key)
	if !apiAuth {
		if s.GetSession("auth") != true {
			s.loginRequired()
			return
		} else if !s.sameSiteRequest() {
			s.Ctx.ResponseWriter.WriteHeader(http.StatusForbidden)
			s.StopRun()
			return
		}
	} else {
		s.SetSession("isAdmin", true)
		s.Data["isAdmin"] = true
	}
	action := s.controllerName + "/" + s.actionName
	method := s.Ctx.Request.Method
	if mutatingActions[action] && method != http.MethodPost {
		s.Ctx.ResponseWriter.Header().Set("Allow", http.MethodPost)
		s.Ctx.ResponseWriter.WriteHeader(http.StatusMethodNotAllowed)
		s.StopRun()
		return
	}
	if formActions[action] && method != http.MethodGet && method != http.MethodPost {
		s.Ctx.ResponseWriter.Header().Set("Allow", "GET, POST")
		s.Ctx.ResponseWriter.WriteHeader(http.StatusMethodNotAllowed)
		s.StopRun()
		return
	}
	if s.GetSession("isAdmin") != nil && !s.GetSession("isAdmin").(bool) {
		// The session outlives the account: re-check that the client still
		// exists and is enabled (expired clients are disabled by the server).
		if cl, err := file.GetDb().GetClient(s.GetSession("clientId").(int)); err != nil || !cl.Status {
			s.DestroySession()
			secureSessionCookies(s.Ctx.ResponseWriter.Header())
			s.loginRequired()
			return
		}
		s.Ctx.Input.SetData("client_id", s.GetSession("clientId").(int))
		s.Ctx.Input.SetParam("client_id", strconv.Itoa(s.GetSession("clientId").(int)))
		s.Data["isAdmin"] = false
		s.Data["username"] = s.GetSession("username")
		s.CheckUserAuth()
	} else {
		s.Data["isAdmin"] = true
	}
	globalSettings := file.GetDb().GetGlobalSettings()
	s.Data["allow_user_login"] = globalSettings.AllowUserLogin
	s.Data["allow_flow_limit"] = globalSettings.AllowFlowLimit
	s.Data["allow_rate_limit"] = globalSettings.AllowRateLimit
	s.Data["allow_connection_num_limit"] = globalSettings.AllowConnectionNumLimit
	s.Data["allow_multi_ip"] = globalSettings.AllowMultiIp
	s.Data["system_info_display"] = globalSettings.SystemInfoDisplay
	s.Data["allow_tunnel_num_limit"] = globalSettings.AllowTunnelNumLimit
	s.Data["allow_local_proxy"] = globalSettings.AllowLocalProxy
	s.Data["allow_user_change_username"] = globalSettings.AllowUserChangeUsername
	httpPort := beego.AppConfig.String("http_proxy_port")
	s.Data["http_proxy_listen_port"] = httpPort
	s.Data["https_proxy_listen_port"] = beego.AppConfig.String("https_proxy_port")
	if httpPort != "80" && globalSettings.ShowHttpProxyPort {
		s.Data["http_proxy_port"] = ":" + httpPort
	}
}

func (s *BaseController) loginRequired() {
	loginURL := strings.TrimRight(beego.AppConfig.String("web_base_url"), "/") + "/login/index"
	if !strings.HasPrefix(loginURL, "/") {
		loginURL = "/" + loginURL
	}
	if s.Ctx.Input.IsAjax() {
		s.Ctx.Output.SetStatus(http.StatusUnauthorized)
		s.Data["json"] = map[string]interface{}{"status": 0, "msg": "session expired", "login_url": loginURL}
		s.ServeJSON()
	} else {
		s.Redirect(loginURL, http.StatusFound)
	}
	s.StopRun()
}

// 加载模板
func (s *BaseController) display(tpl ...string) {
	s.Data["web_base_url"] = beego.AppConfig.String("web_base_url")
	s.Data["repository_url"] = "https://github.com/" + version.Repository
	var tplname string
	if s.Data["menu"] == nil {
		s.Data["menu"] = s.actionName
	}
	if len(tpl) > 0 {
		tplname = strings.Join([]string{tpl[0], "html"}, ".")
	} else {
		tplname = s.controllerName + "/" + s.actionName + ".html"
	}
	ip := s.Ctx.Request.Host
	s.Data["ip"] = common.GetIpByAddr(ip)

	global := file.GetDb().GetGlobal()
	if global != nil && global.ServerUrl != "" && global.ServerUrl != ip {
		// 替换掉 http:// 或者 https://
		ip = global.ServerUrl
		ip = strings.ReplaceAll(ip, "http://", "")
		ip = strings.ReplaceAll(ip, "https://", "")
		s.Data["ip"] = ip
	}

	s.Data["bridgeType"] = beego.AppConfig.String("bridge_type")
	if common.IsWindows() {
		s.Data["win"] = "npc.exe"
	} else {
		s.Data["win"] = "./npc"
	}

	s.Data["p"] = strconv.Itoa(server.Bridge.TunnelPort)
	s.Data["version"] = version.VERSION

	if bridge.ServerTlsEnable {
		tlsPort := strconv.Itoa(beego.AppConfig.DefaultInt("tls_bridge_port", 8025))
		s.Data["tls_p"] = tlsPort
		s.Data["tls_enable"] = true
		s.Data["p1"] = strconv.Itoa(server.Bridge.TunnelPort) + " / " + tlsPort
	} else {
		s.Data["tls_enable"] = false
		s.Data["p1"] = strconv.Itoa(server.Bridge.TunnelPort)
	}

	s.Data["proxyPort"] = beego.AppConfig.String("hostPort")
	s.Layout = "public/layout.html"
	s.TplName = tplname
}

// 错误
func (s *BaseController) error() {
	s.Data["web_base_url"] = beego.AppConfig.String("web_base_url")
	s.Layout = "public/layout.html"
	s.TplName = "public/error.html"
}

// mutatingActions only change state; their GET form would let a link or an
// image on another site trigger them.
var mutatingActions = map[string]bool{
	"client/del": true, "client/changestatus": true,
	"index/del": true, "index/stop": true, "index/start": true, "index/copy": true,
	"index/delhost": true, "index/hoststop": true, "index/hoststart": true,
	"global/save": true,
}

var formActions = map[string]bool{
	"client/add": true, "client/edit": true,
	"index/add": true, "index/edit": true,
	"index/addhost": true, "index/edithost": true,
}

func (s *BaseController) sameSiteRequest() bool {
	switch s.Ctx.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if s.Ctx.Input.Header("X-Requested-With") != "XMLHttpRequest" {
		return false
	}
	source := s.Ctx.Request.Header.Get("Origin")
	if source == "" {
		source = s.Ctx.Request.Header.Get("Referer")
	}
	origin, err := url.Parse(source)
	if err != nil || origin.User != nil || origin.Host == "" || (origin.Scheme != "http" && origin.Scheme != "https") {
		return false
	}
	expected := &url.URL{Scheme: s.Ctx.Input.Scheme(), Host: s.Ctx.Request.Host}
	port := func(address *url.URL) string {
		if value := address.Port(); value != "" {
			return value
		}
		if address.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return origin.Scheme == expected.Scheme && strings.EqualFold(origin.Hostname(), expected.Hostname()) && port(origin) == port(expected)
}

// isAdmin reports whether the session belongs to the administrator.
func (s *BaseController) isAdmin() bool {
	admin, _ := s.GetSession("isAdmin").(bool)
	return admin
}

// localProxyParam reads the local_proxy flag, which only the administrator
// may set: it makes nps dial the target itself instead of going through npc.
func (s *BaseController) localProxyParam(current bool) bool {
	if !s.isAdmin() || !s.Ctx.Request.Form.Has("local_proxy") || !file.GetDb().GetGlobalSettings().AllowLocalProxy {
		return current
	}
	return s.GetBoolNoErr("local_proxy")
}

// certParamsAllowed rejects certificate paths from client users: a path is
// read from the server's disk, so only PEM content may be pasted by them.
func (s *BaseController) certParamsAllowed() bool {
	if s.isAdmin() {
		return true
	}
	for _, k := range []string{"cert_file_path", "key_file_path"} {
		if v := strings.TrimSpace(s.GetString(k)); v != "" && !strings.Contains(v, "-----BEGIN") {
			return false
		}
	}
	return true
}

// getEscapeString
func (s *BaseController) getEscapeString(key string) string {
	return html.EscapeString(s.GetString(key))
}

// 去掉没有err返回值的int
func (s *BaseController) GetIntNoErr(key string, def ...int) int {
	strv := s.Ctx.Input.Query(key)
	if len(strv) == 0 {
		if len(def) > 0 {
			return def[0]
		}
		return 0
	}
	val, err := strconv.Atoi(strv)
	if err != nil || !validNumericParameter(key, val) {
		s.Ctx.Output.SetStatus(http.StatusBadRequest)
		s.AjaxErr("Invalid numeric parameter: " + key)
	}
	return val
}

func validNumericParameter(key string, value int) bool {
	switch key {
	case "rate_limit":
		return value >= 0 && value <= int(^uint(0)>>1)/1024
	case "flow_limit":
		return value >= 0 && int64(value) <= int64(^uint64(0)>>1)/(1024*1024)
	case "quota", "max_conn", "max_tunnel", "port", "offset", "limit", "flow_inlet", "flow_export":
		return value >= 0
	default:
		return true
	}
}

// 获取去掉错误的bool值
func (s *BaseController) GetBoolNoErr(key string, def ...bool) bool {
	strv := s.Ctx.Input.Query(key)
	if len(strv) == 0 && len(def) > 0 {
		return def[0]
	}
	val, _ := strconv.ParseBool(strv)
	return val
}

// ajax正确返回
func (s *BaseController) AjaxOk(str string) {
	s.Data["json"] = ajax(str, 1)
	s.ServeJSON()
	s.StopRun()
}

// ajax正确返回
func (s *BaseController) AjaxOkWithId(str string, id int) {
	s.Data["json"] = ajaxWithId(str, 1, id)
	s.ServeJSON()
	s.StopRun()
}

// ajax错误返回
func (s *BaseController) AjaxErr(str string) {
	s.Data["json"] = ajax(str, 0)
	s.ServeJSON()
	s.StopRun()
}

// 组装ajax
func ajax(str string, status int) map[string]interface{} {
	json := make(map[string]interface{})
	json["status"] = status
	json["msg"] = str
	return json
}

// 组装ajax
func ajaxWithId(str string, status int, id int) map[string]interface{} {
	json := make(map[string]interface{})
	json["status"] = status
	json["msg"] = str
	json["id"] = id
	return json
}

// ajax table返回
func (s *BaseController) AjaxTable(list interface{}, cnt int, recordsTotal int, kwargs map[string]interface{}) {
	json := make(map[string]interface{})
	json["rows"] = list
	json["total"] = recordsTotal
	if kwargs != nil {
		for k, v := range kwargs {
			if v != nil {
				json[k] = v
			}
		}
	}
	s.Data["json"] = json
	s.ServeJSON()
	s.StopRun()
}

// ajax table参数
func (s *BaseController) GetAjaxParams() (start, limit int) {
	return s.GetIntNoErr("offset"), s.GetIntNoErr("limit")
}

func (s *BaseController) SetInfo(name string) {
	s.Data["name"] = name
}

func (s *BaseController) SetType(name string) {
	s.Data["type"] = name
}

func (s *BaseController) CheckUserAuth() {
	// Global settings and the dashboard expose and control the whole server.
	if s.controllerName == "global" {
		// Output.SetStatus alone is lost when StopRun aborts before a body is written.
		s.Ctx.ResponseWriter.WriteHeader(http.StatusForbidden)
		s.StopRun()
		return
	}
	if s.controllerName == "index" && (s.actionName == "index" || s.actionName == "checkupdate") {
		s.Redirect(beego.AppConfig.String("web_base_url")+"/client/list", 302)
		s.StopRun()
		return
	}
	if s.controllerName == "client" {
		// Enabling, disabling and deleting accounts is the admin's call.
		if s.actionName == "changestatus" || s.actionName == "del" {
			s.Ctx.ResponseWriter.WriteHeader(http.StatusForbidden)
			s.StopRun()
			return
		}
		if s.actionName == "add" {
			s.StopRun()
			return
		}
		if id := s.GetIntNoErr("id"); id != 0 {
			if id != s.GetSession("clientId").(int) {
				s.StopRun()
				return
			}
		}
	}
	if s.controllerName == "index" {
		if id := s.GetIntNoErr("id"); id != 0 {
			belong := false
			if strings.Contains(s.actionName, "h") {
				if v, ok := file.GetDb().JsonDb.Hosts.Load(id); ok {
					if v.(*file.Host).Client.Id == s.GetSession("clientId").(int) {
						belong = true
					}
				}
			} else {
				if v, ok := file.GetDb().JsonDb.Tasks.Load(id); ok {
					if v.(*file.Tunnel).Client.Id == s.GetSession("clientId").(int) {
						belong = true
					}
				}
			}
			if !belong {
				s.StopRun()
			}
		}
	}
}
