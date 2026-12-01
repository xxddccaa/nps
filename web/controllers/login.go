package controllers

import (
	"github.com/astaxie/beego/cache"
	"github.com/astaxie/beego/utils/captcha"
	"html"
	"net"
	"strings"
	"sync"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/file"
	"ehang.io/nps/lib/version"
	"ehang.io/nps/server"
	"github.com/astaxie/beego"
)

type LoginController struct {
	beego.Controller
}

var cpt *captcha.Captcha

func (self *LoginController) Prepare() {
	secureSessionCookies(self.Ctx.ResponseWriter.Header())
}

const (
	maxLoginFailures = 10
	loginLockWindow  = time.Minute
	maxLoginRecords  = 10000
)

var loginLimit = newLoginLimiter()

type record struct {
	hasLoginFailTimes int
	pending           int
	lastLoginTime     time.Time
}

// loginLimiter locks an address out for a minute after maxLoginFailures
// failed logins. acquire reserves the attempt under the lock, so parallel
// guesses cannot all pass the check before their failures are counted.
type loginLimiter struct {
	mu sync.Mutex
	m  map[string]*record
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{m: make(map[string]*record)}
}

func (l *loginLimiter) acquire(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	r := l.m[ip]
	if r != nil && r.pending == 0 && now.Sub(r.lastLoginTime) >= loginLockWindow {
		delete(l.m, ip)
		r = nil
	}
	if r != nil && r.hasLoginFailTimes+r.pending >= maxLoginFailures {
		return false
	}
	if r == nil {
		if len(l.m) >= maxLoginRecords {
			l.pruneLocked(now)
		}
		r = &record{}
		l.m[ip] = r
	}
	r.pending++
	r.lastLoginTime = now
	return true
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.m[ip]
	if r == nil {
		r = &record{}
		l.m[ip] = r
	}
	if r.pending > 0 {
		r.pending--
	}
	r.hasLoginFailTimes++
	r.lastLoginTime = time.Now()
}

func (l *loginLimiter) success(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, ip)
}

func (l *loginLimiter) pruneLocked(now time.Time) {
	for ip, r := range l.m {
		if r.pending == 0 && now.Sub(r.lastLoginTime) >= loginLockWindow {
			delete(l.m, ip)
		}
	}
}

// InitCaptcha registers the captcha image route and the create_captcha template
// function. The image URL prefix must include web_base_url, otherwise the login
// page would request the captcha from the site root and fail behind a reverse
// proxy that only forwards the web_base_url sub path.
//
// It must be called after beego.LoadAppConfig, so it cannot live in init():
// package init() runs before main() loads conf/nps.conf, where web_base_url
// would still be empty.
func InitCaptcha() {
	// use beego cache system store the captcha data
	store := cache.NewMemoryCache()
	base := strings.TrimSuffix(beego.AppConfig.String("web_base_url"), "/")
	if base != "" && !strings.HasPrefix(base, "/") {
		base = "/" + base
	}
	cpt = captcha.NewWithFilter(base+"/captcha/", store)
}

func (self *LoginController) Index() {
	webBaseUrl := beego.AppConfig.String("web_base_url")
	self.Data["web_base_url"] = webBaseUrl
	globalSettings := file.GetDb().GetGlobalSettings()
	self.Data["register_allow"] = globalSettings.AllowUserRegister
	self.Data["captcha_open"] = globalSettings.OpenCaptcha
	self.Data["version"] = version.VERSION
	self.TplName = "login/index.html"
}

func (self *LoginController) Verify() {
	username := self.GetString("username")
	password := self.GetString("password")
	captchaOpen := file.GetDb().GetGlobalSettings().OpenCaptcha
	if captchaOpen {
		if !cpt.VerifyReq(self.Ctx.Request) {
			self.Data["json"] = map[string]interface{}{"status": 0, "msg": "the verification code is wrong, please get it again and try again"}
			self.ServeJSON()
			return
		}
	}
	if self.doLogin(username, password) {
		self.Data["json"] = map[string]interface{}{"status": 1, "msg": "login success"}
	} else {
		self.Data["json"] = map[string]interface{}{"status": 0, "msg": "username or password incorrect"}
	}
	self.ServeJSON()
}

func (self *LoginController) doLogin(username, password string) bool {
	ip, _, _ := net.SplitHostPort(self.Ctx.Request.RemoteAddr)
	if !loginLimit.acquire(ip) {
		return false
	}
	if username == "" || password == "" {
		loginLimit.fail(ip)
		return false
	}
	var auth bool
	if password == beego.AppConfig.String("web_password") && username == beego.AppConfig.String("web_username") {
		self.SetSession("isAdmin", true)
		self.DelSession("clientId")
		self.DelSession("username")
		auth = true
		server.Bridge.AllowIp(common.GetIpByAddr(self.Ctx.Input.IP()), 0, time.Now().Add(time.Hour*time.Duration(2)))
	}
	allowUserLogin := file.GetDb().GetGlobalSettings().AllowUserLogin
	if allowUserLogin && !auth {
		file.GetDb().JsonDb.Clients.Range(func(key, value interface{}) bool {
			v := value.(*file.Client)
			if !v.Status || v.NoDisplay {
				return true
			}
			if v.WebUserName == "" && v.WebPassword == "" {
				if username != "user" || !storedCredentialMatches(v.VerifyKey, password) {
					return true
				} else {
					auth = true
				}
			}
			if !auth && storedCredentialMatches(v.WebPassword, password) && storedCredentialMatches(v.WebUserName, username) {
				auth = true
			}
			if auth {
				self.SetSession("isAdmin", false)
				self.SetSession("clientId", v.Id)
				self.SetSession("username", v.WebUserName)
				return false
			}
			return true
		})
	}
	if auth {
		self.SessionRegenerateID()
		secureSessionCookies(self.Ctx.ResponseWriter.Header())
		self.SetSession("auth", true)
		loginLimit.success(ip)
		return true
	}
	loginLimit.fail(ip)
	return false
}

func storedCredentialMatches(stored, submitted string) bool {
	return stored == submitted || html.UnescapeString(stored) == submitted
}

func (self *LoginController) Register() {
	if self.Ctx.Request.Method == "GET" {
		self.Data["web_base_url"] = beego.AppConfig.String("web_base_url")
		self.Data["version"] = version.VERSION
		self.TplName = "login/register.html"
	} else {
		if !file.GetDb().GetGlobalSettings().AllowUserRegister {
			self.Data["json"] = map[string]interface{}{"status": 0, "msg": "register is not allow"}
			self.ServeJSON()
			return
		}
		if self.GetString("username") == "" || self.GetString("password") == "" || self.GetString("username") == beego.AppConfig.String("web_username") {
			self.Data["json"] = map[string]interface{}{"status": 0, "msg": "please check your input"}
			self.ServeJSON()
			return
		}
		t := &file.Client{
			Status:      true,
			Cnf:         &file.Config{},
			WebUserName: html.EscapeString(self.GetString("username")),
			WebPassword: html.EscapeString(self.GetString("password")),
			Flow:        &file.Flow{},
		}
		if err := file.GetDb().NewClient(t); err != nil {
			self.Data["json"] = map[string]interface{}{"status": 0, "msg": err.Error()}
		} else {
			self.Data["json"] = map[string]interface{}{"status": 1, "msg": "register success"}
		}
		self.ServeJSON()
	}
}

func (self *LoginController) Out() {
	self.DestroySession()
	secureSessionCookies(self.Ctx.ResponseWriter.Header())
	self.Redirect(beego.AppConfig.String("web_base_url")+"/login/index", 302)
}
