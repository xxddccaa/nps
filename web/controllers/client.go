package controllers

import (
	"strings"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/file"
	"ehang.io/nps/lib/rate"
	"ehang.io/nps/server"
	"github.com/astaxie/beego"
)

type ClientController struct {
	BaseController
}

func (s *ClientController) List() {
	if s.Ctx.Request.Method == "GET" {
		s.Data["menu"] = "client"
		s.SetInfo("client")
		s.display("client/list")
		return
	}
	start, length := s.GetAjaxParams()
	clientIdSession := s.GetSession("clientId")
	var clientId int
	if clientIdSession == nil {
		clientId = 0
	} else {
		clientId = clientIdSession.(int)
	}
	list, cnt := server.GetClientList(start, length, s.getEscapeString("search"), s.getEscapeString("sort"), s.getEscapeString("order"), clientId)
	cmd := make(map[string]interface{})
	ip := s.Ctx.Request.Host
	cmd["ip"] = common.GetIpByAddr(ip)
	cmd["bridgeType"] = beego.AppConfig.String("bridge_type")
	cmd["bridgePort"] = server.Bridge.TunnelPort
	s.AjaxTable(list, cnt, cnt, cmd)
}

// 添加客户端
func (s *ClientController) Add() {
	if s.Ctx.Request.Method == "GET" {
		s.Data["menu"] = "client"
		s.SetInfo("add client")
		s.display()
	} else {
		remark := s.getEscapeString("remark")
		webUserName := s.getEscapeString("web_username")
		webPassword := s.getEscapeString("web_password")
		if msg := validateClientWebPair(webUserName, webPassword); msg != "" {
			s.AjaxErr(msg)
			return
		}
		t := &file.Client{
			VerifyKey: s.getEscapeString("vkey"),
			Status:    true,
			Remark:    remark,
			Cnf: &file.Config{
				U:        s.getEscapeString("u"),
				P:        s.getEscapeString("p"),
				Compress: common.GetBoolByStr(s.getEscapeString("compress")),
				Crypt:    s.GetBoolNoErr("crypt"),
			},
			ConfigConnAllow: s.GetBoolNoErr("config_conn_allow"),
			RateLimit:       s.GetIntNoErr("rate_limit"),
			MaxConn:         s.GetIntNoErr("max_conn"),
			WebUserName:     webUserName,
			WebPassword:     webPassword,
			MaxTunnelNum:    s.GetIntNoErr("max_tunnel"),
			Flow: &file.Flow{
				ExportFlow: 0,
				InletFlow:  0,
				FlowLimit:  int64(s.GetIntNoErr("flow_limit")),
			},
			BlackIpList: RemoveRepeatedElement(strings.Split(s.getEscapeString("blackiplist"), "\r\n")),
			IpWhite:     s.GetBoolNoErr("ipwhite"),
			IpWhitePass: s.getEscapeString("ipwhitepass"),
			IpWhiteList: RemoveRepeatedElement(strings.Split(s.getEscapeString("ipwhitelist"), "\r\n")),
			ExpireTime:  normalizeExpireTime(s.getEscapeString("expire_time")),
			CreateTime:  time.Now().Format("2006-01-02 15:04:05"),
		}
		if err := file.GetDb().NewClient(t); err != nil {
			s.AjaxErr(err.Error())
			return
		}
		s.AjaxOkWithId("add success", t.Id)
	}
}
func (s *ClientController) GetClient() {
	if s.Ctx.Request.Method == "POST" {
		id := s.GetIntNoErr("id")
		data := make(map[string]interface{})
		if c, err := file.GetDb().GetClient(id); err != nil {
			data["code"] = 0
		} else {
			data["code"] = 1
			data["data"] = c
		}
		s.Data["json"] = data
		s.ServeJSON()
	}
}

// 修改客户端
func (s *ClientController) Edit() {
	id := s.GetIntNoErr("id")
	if s.Ctx.Request.Method == "GET" {
		s.Data["menu"] = "client"
		if c, err := file.GetDb().GetClient(id); err != nil {
			s.error()
		} else {
			s.Data["c"] = c
			s.Data["BlackIpList"] = strings.Join(c.BlackIpList, "\r\n")
			s.Data["IpWhiteList"] = strings.Join(c.IpWhiteList, "\r\n")
		}
		s.SetInfo("edit client")
		s.display()
	} else {
		if c, err := file.GetDb().GetClient(id); err != nil {
			s.error()
			s.AjaxErr("client ID not found")
			return
		} else {
			escapeInput := func(key, current string) string {
				if !s.Ctx.Request.Form.Has(key) {
					return current
				}
				return s.getEscapeString(key)
			}
			intInput := func(key string, current int) int {
				if !s.Ctx.Request.Form.Has(key) {
					return current
				}
				return s.GetIntNoErr(key)
			}
			boolInput := func(key string, current bool) bool {
				if !s.Ctx.Request.Form.Has(key) {
					return current
				}
				return s.GetBoolNoErr(key)
			}
			webUserName := c.WebUserName
			webPassword := escapeInput("web_password", c.WebPassword)
			canChangeUserName := s.GetSession("isAdmin").(bool) || file.GetDb().GetGlobalSettings().AllowUserChangeUsername
			if canChangeUserName {
				webUserName = escapeInput("web_username", c.WebUserName)
				if msg := validateClientWebPair(webUserName, webPassword); msg != "" {
					s.AjaxErr(msg)
					return
				}
			}
			if canChangeUserName && webUserName != "" {
				if webUserName == beego.AppConfig.String("web_username") || !file.GetDb().VerifyUserName(webUserName, c.Id) {
					s.AjaxErr("web login username duplicate, please reset")
					return
				}
			}
			previousRateLimit := c.RateLimit
			if s.GetSession("isAdmin").(bool) {
				vkey := escapeInput("vkey", c.VerifyKey)
				if vkey == "" {
					s.AjaxErr("vkey is required")
					return
				}
				if !file.GetDb().VerifyVkey(vkey, c.Id) {
					s.AjaxErr("Vkey duplicate, please reset")
					return
				}
				flowLimit, inlet, export := c.Flow.FlowLimit, c.Flow.InletFlow, c.Flow.ExportFlow
				if s.Ctx.Request.Form.Has("flow_limit") {
					flowLimit = int64(s.GetIntNoErr("flow_limit"))
				}
				if s.Ctx.Request.Form.Has("flow_inlet") {
					inlet = int64(s.GetIntNoErr("flow_inlet"))
				}
				if s.Ctx.Request.Form.Has("flow_export") {
					export = int64(s.GetIntNoErr("flow_export"))
				}
				rateLimit := intInput("rate_limit", c.RateLimit)
				maxConn := intInput("max_conn", c.MaxConn)
				maxTunnel := intInput("max_tunnel", c.MaxTunnelNum)
				c.VerifyKey = vkey
				c.Flow.FlowLimit, c.Flow.InletFlow, c.Flow.ExportFlow = flowLimit, inlet, export
				c.RateLimit, c.MaxConn, c.MaxTunnelNum = rateLimit, maxConn, maxTunnel
				c.ConfigConnAllow = boolInput("config_conn_allow", c.ConfigConnAllow)
				if s.Ctx.Request.Form.Has("expire_time") {
					c.ExpireTime = normalizeExpireTime(s.getEscapeString("expire_time"))
				}
			}
			c.Remark = escapeInput("remark", c.Remark)
			c.Cnf.U = escapeInput("u", c.Cnf.U)
			c.Cnf.P = escapeInput("p", c.Cnf.P)
			if s.Ctx.Request.Form.Has("compress") {
				c.Cnf.Compress = common.GetBoolByStr(s.getEscapeString("compress"))
			}
			c.Cnf.Crypt = boolInput("crypt", c.Cnf.Crypt)
			if canChangeUserName {
				c.WebUserName = webUserName
			}
			c.WebPassword = webPassword
			c.IpWhite = boolInput("ipwhite", c.IpWhite)
			c.IpWhitePass = escapeInput("ipwhitepass", c.IpWhitePass)
			if s.Ctx.Request.Form.Has("ipwhitelist") {
				c.IpWhiteList = RemoveRepeatedElement(strings.Split(s.getEscapeString("ipwhitelist"), "\r\n"))
			}
			if c.Rate == nil || previousRateLimit != c.RateLimit {
				if c.Rate != nil {
					c.Rate.Stop()
				}
				if c.RateLimit > 0 {
					c.Rate = rate.NewRate(int64(c.RateLimit * 1024))
				} else {
					c.Rate = rate.NewRate((2 << 23) * 1024)
				}
				c.Rate.Start()
			}

			if s.Ctx.Request.Form.Has("blackiplist") {
				c.BlackIpList = RemoveRepeatedElement(strings.Split(s.getEscapeString("blackiplist"), "\r\n"))
			}
			file.GetDb().JsonDb.StoreClientsToJsonFile()
		}
		s.AjaxOk("save success")
	}
}

func RemoveRepeatedElement(arr []string) (newArr []string) {
	newArr = make([]string, 0)
	for i := 0; i < len(arr); i++ {
		// 过滤空IP
		if strings.TrimSpace(arr[i]) == "" {
			continue
		}
		repeat := false
		for j := i + 1; j < len(arr); j++ {
			if arr[i] == arr[j] {
				repeat = true
				break
			}
		}
		if !repeat {
			newArr = append(newArr, arr[i])
		}
	}
	return
}

// expireTimeFormats 支持的到期时间输入格式
var expireTimeFormats = []string{
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02",
}

// ParseExpireTime 将多种格式的到期时间字符串解析为 time.Time
// 留空或无法解析返回 ok=false
func ParseExpireTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, f := range expireTimeFormats {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// normalizeExpireTime 将用户提交的到期时间统一为 "2006-01-02 15:04:05"
// 无法解析则返回空串表示不限制
func normalizeExpireTime(s string) string {
	if t, ok := ParseExpireTime(s); ok {
		return t.Format("2006-01-02 15:04:05")
	}
	return ""
}

// 更改状态
func (s *ClientController) ChangeStatus() {
	id := s.GetIntNoErr("id")
	client, err := file.GetDb().GetClient(id)
	if err != nil {
		s.AjaxErr("modified fail")
		return
	}
	client.Status = s.GetBoolNoErr("status")
	if client.Status == false {
		server.DelClientConnect(client.Id)
	}
	s.AjaxOk("modified success")
}

// 删除客户端
func (s *ClientController) Del() {
	id := s.GetIntNoErr("id")
	if _, err := file.GetDb().GetClient(id); err != nil {
		s.AjaxErr("client ID not found")
		return
	}
	if err := file.GetDb().DelClient(id); err != nil {
		s.AjaxErr("delete error")
		return
	}
	server.DelTunnelAndHostByClientId(id, false)
	server.DelClientConnect(id)
	s.AjaxOk("delete success")
}
