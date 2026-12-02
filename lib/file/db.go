package file

import (
	"crypto/md5"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/rate"
)

type DbUtils struct {
	JsonDb *JsonDb
}

var (
	Db   *DbUtils
	once sync.Once
)

// init csv from file
func GetDb() *DbUtils {
	once.Do(func() {
		jsonDb := NewJsonDb(common.GetRunPath())
		jsonDb.LoadClientFromJsonFile()
		jsonDb.LoadTaskFromJsonFile()
		jsonDb.LoadHostFromJsonFile()
		jsonDb.LoadGlobalFromJsonFile()
		Db = &DbUtils{JsonDb: jsonDb}
	})
	return Db
}

func (s *DbUtils) GetClientList(start, length int, search, sortField, order string, clientId int) ([]*Client, int) {
	all := make([]*Client, 0)
	s.JsonDb.Clients.Range(func(key, value interface{}) bool {
		v := value.(*Client)
		if v.NoDisplay {
			return true
		}
		if clientId != 0 && clientId != v.Id {
			return true
		}
		if search != "" && !(v.Id == common.GetIntNoErrByStr(search) || strings.Contains(v.VerifyKey, search) || strings.Contains(v.Remark, search) || strings.Contains(v.Addr, search) || strings.Contains(v.LocalAddr, search)) {
			return true
		}
		all = append(all, v)
		return true
	})
	SortClients(all, sortField, order)
	return paginateClients(all, start, length)
}

func paginateClients(all []*Client, start, length int) ([]*Client, int) {
	cnt := len(all)
	if start < 0 {
		start = 0
	}
	if length <= 0 {
		return []*Client{}, cnt
	}
	if start >= cnt {
		return []*Client{}, cnt
	}
	end := start + length
	if end > cnt {
		end = cnt
	}
	return all[start:end], cnt
}

func (s *DbUtils) GetIdByVerifyKey(vKey string, addr string) (id int, err error) {
	var exist bool
	s.JsonDb.Clients.Range(func(key, value interface{}) bool {
		v := value.(*Client)
		if common.Getverifyval(v.VerifyKey) == vKey && v.Status {
			v.Addr = common.GetIpByAddr(addr)
			id = v.Id
			exist = true
			return false
		}
		return true
	})
	if exist {
		return
	}
	return 0, errors.New("not found")
}

func (s *DbUtils) NewTask(t *Tunnel) (err error) {
	s.JsonDb.Tasks.Range(func(key, value interface{}) bool {
		v := value.(*Tunnel)
		if (v.Mode == "secret" || v.Mode == "p2p") && v.Password == t.Password && t.Password != "" {
			err = errors.New(fmt.Sprintf("secret mode keys %s must be unique", t.Password))
			return false
		}
		return true
	})
	if err != nil {
		return
	}
	if t.Flow == nil {
		t.Flow = new(Flow)
	}
	taskIdLock.Lock()
	if t.Id == 0 {
		// Same rule as clients: persisted rows use the auto-increment id,
		// temporary rows use their own decreasing id space.
		if t.NoStore {
			t.Id = getTransientTaskId()
		} else {
			t.Id = int(s.JsonDb.GetTaskId())
		}
	}
	s.JsonDb.Tasks.Store(t.Id, t)
	taskIdLock.Unlock()
	s.JsonDb.StoreTasksToJsonFile()
	return
}

func (s *DbUtils) UpdateTask(t *Tunnel) error {
	s.JsonDb.Tasks.Store(t.Id, t)
	s.JsonDb.StoreTasksToJsonFile()
	return nil
}

func (s *DbUtils) SaveGlobal(t *Glob) error {
	if s.JsonDb.GlobalLoadErr != nil {
		return s.JsonDb.GlobalLoadErr
	}
	s.JsonDb.Global = t
	s.JsonDb.StoreGlobalToJsonFile()
	return nil
}

func (s *DbUtils) DelTask(id int) error {
	taskIdLock.Lock()
	s.JsonDb.Tasks.Delete(id)
	if !s.hasPersistedTaskLocked() {
		atomic.StoreInt32(&s.JsonDb.TaskIncreaseId, 0)
	}
	taskIdLock.Unlock()
	s.JsonDb.StoreTasksToJsonFile()
	return nil
}

// hasPersistedTaskLocked reports whether any tunnel would be written to the
// data file. The caller must hold taskIdLock.
func (s *DbUtils) hasPersistedTaskLocked() bool {
	found := false
	s.JsonDb.Tasks.Range(func(key, value interface{}) bool {
		if !value.(*Tunnel).NoStore {
			found = true
			return false
		}
		return true
	})
	return found
}

// md5 password
// GetTaskByMd5Password finds the tunnel of one of modes whose non-empty
// password hashes to p. Ordinary tunnels usually have no password, so an
// unrestricted lookup would hand them to anyone sending md5("").
func (s *DbUtils) GetTaskByMd5Password(p string, modes ...string) (t *Tunnel) {
	s.JsonDb.Tasks.Range(func(key, value interface{}) bool {
		v := value.(*Tunnel)
		if v.Password == "" || crypt.Md5(v.Password) != p {
			return true
		}
		for _, m := range modes {
			if v.Mode == m {
				t = v
				return false
			}
		}
		return true
	})
	return
}

func (s *DbUtils) GetTask(id int) (t *Tunnel, err error) {
	if v, ok := s.JsonDb.Tasks.Load(id); ok {
		t = v.(*Tunnel)
		return
	}
	err = errors.New("not found")
	return
}

func (s *DbUtils) DelHost(id int) error {
	hostIdLock.Lock()
	s.JsonDb.Hosts.Delete(id)
	if !s.hasPersistedHostLocked() {
		atomic.StoreInt32(&s.JsonDb.HostIncreaseId, 0)
	}
	hostIdLock.Unlock()
	s.JsonDb.StoreHostToJsonFile()
	return nil
}

// hasPersistedHostLocked reports whether any host would be written to the
// data file. The caller must hold hostIdLock.
func (s *DbUtils) hasPersistedHostLocked() bool {
	found := false
	s.JsonDb.Hosts.Range(func(key, value interface{}) bool {
		if !value.(*Host).NoStore {
			found = true
			return false
		}
		return true
	})
	return found
}

func (s *DbUtils) IsHostExist(h *Host) bool {
	var exist bool
	s.JsonDb.Hosts.Range(func(key, value interface{}) bool {
		v := value.(*Host)
		// 已停用的记录不参与查重：允许为同一域名保留多条记录，但同一时间只能启用一条（#340）
		if v.Id != h.Id && !v.IsClose && v.Host == h.Host && normalizeHostLocation(h.Location) == normalizeHostLocation(v.Location) && (v.Scheme == "all" || v.Scheme == h.Scheme) {
			exist = true
			return false
		}
		return true
	})
	return exist
}

func normalizeHostLocation(location string) string {
	if location == "" {
		return "/"
	}
	return location
}

func (s *DbUtils) NewHost(t *Host) error {
	if t.Location == "" {
		t.Location = "/"
	}
	if s.IsHostExist(t) {
		return errors.New("host has exist")
	}
	if t.Flow == nil {
		t.Flow = new(Flow)
	}
	hostIdLock.Lock()
	if t.Id == 0 {
		if t.NoStore {
			t.Id = getTransientHostId()
		} else {
			t.Id = int(s.JsonDb.GetHostId())
		}
	}
	s.JsonDb.Hosts.Store(t.Id, t)
	hostIdLock.Unlock()
	s.JsonDb.StoreHostToJsonFile()
	return nil
}

func (s *DbUtils) GetHost(start, length int, id int, search, sortField, order string) ([]*Host, int) {
	all := make([]*Host, 0)
	s.JsonDb.Hosts.Range(func(key, value interface{}) bool {
		v := value.(*Host)
		if search != "" {
			vkey := ""
			if v.Client != nil {
				vkey = v.Client.VerifyKey
			}
			if !(v.Id == common.GetIntNoErrByStr(search) || strings.Contains(v.Host, search) || strings.Contains(v.Remark, search) || strings.Contains(vkey, search)) {
				return true
			}
		}
		if id != 0 && (v.Client == nil || v.Client.Id != id) {
			return true
		}
		all = append(all, v)
		return true
	})
	SortHosts(all, sortField, order)
	return paginateHosts(all, start, length)
}

func paginateHosts(all []*Host, start, length int) ([]*Host, int) {
	cnt := len(all)
	if start < 0 {
		start = 0
	}
	if length <= 0 {
		return []*Host{}, cnt
	}
	if start >= cnt {
		return []*Host{}, cnt
	}
	end := start + length
	if end > cnt {
		end = cnt
	}
	return all[start:end], cnt
}

func (s *DbUtils) DelClient(id int) error {
	clientIdLock.Lock()
	if v, ok := s.JsonDb.Clients.LoadAndDelete(id); ok && v.(*Client).Rate != nil {
		v.(*Client).Rate.Stop()
	}
	// A database id only moves forward while rows exist. Once the last
	// persisted client is gone the data file is empty, so numbering may
	// safely restart from 1.
	if !s.hasPersistedClientLocked() {
		atomic.StoreInt32(&s.JsonDb.ClientIncreaseId, 0)
	}
	clientIdLock.Unlock()
	s.JsonDb.StoreClientsToJsonFile()
	return nil
}

// hasPersistedClientLocked reports whether any client would be written to the
// data file. NoStore clients use their own negative id space and do not count.
// The caller must hold clientIdLock.
func (s *DbUtils) hasPersistedClientLocked() bool {
	found := false
	s.JsonDb.Clients.Range(func(key, value interface{}) bool {
		if !value.(*Client).NoStore {
			found = true
			return false
		}
		return true
	})
	return found
}

// transClientId gives NoStore (temporary) clients their own decreasing id space.
// They must not consume the persisted auto-increment id, otherwise every server
// restart or public-vkey connection would leave a gap in the client numbering.
var transClientId int32

func getTransientClientId() int {
	return int(atomic.AddInt32(&transClientId, -1))
}

var transTaskId int32

func getTransientTaskId() int {
	return int(atomic.AddInt32(&transTaskId, -1))
}

var transHostId int32

func getTransientHostId() int {
	return int(atomic.AddInt32(&transHostId, -1))
}

// The allocation locks keep "assign id + store" and "delete + reset counter"
// atomic, so an empty data file can safely restart the ids from 1.
var (
	clientIdLock sync.Mutex
	taskIdLock   sync.Mutex
	hostIdLock   sync.Mutex
)

func (s *DbUtils) NewClient(c *Client) error {
	var isNotSet bool
	if c.WebUserName != "" && !s.VerifyUserName(c.WebUserName, c.Id) {
		return errors.New("web login username duplicate, please reset")
	}
reset:
	if c.VerifyKey == "" || isNotSet {
		isNotSet = true
		c.VerifyKey = crypt.GetVkey()
	}
	if c.RateLimit == 0 {
		c.Rate = rate.NewRate((2 << 23) * 1024)
	} else if c.Rate == nil {
		c.Rate = rate.NewRate(int64(c.RateLimit * 1024))
	}
	c.Rate.Start()
	if !s.VerifyVkey(c.VerifyKey, c.Id) {
		if isNotSet {
			goto reset
		}
		return errors.New("Vkey duplicate, please reset")
	}
	if c.Flow == nil {
		c.Flow = new(Flow)
	}
	clientIdLock.Lock()
	if c.Id == 0 {
		// Persisted clients keep the auto-increment behaviour of a database id:
		// ids only move forward and are never reused after a deletion.
		if c.NoStore {
			c.Id = getTransientClientId()
		} else {
			c.Id = int(s.JsonDb.GetClientId())
		}
	} else if _, exists := s.JsonDb.Clients.Load(c.Id); exists {
		clientIdLock.Unlock()
		c.Rate.Stop()
		return errors.New("client id already exists")
	}
	s.JsonDb.Clients.Store(c.Id, c)
	clientIdLock.Unlock()
	s.JsonDb.StoreClientsToJsonFile()
	return nil
}

func (s *DbUtils) VerifyVkey(vkey string, id int) (res bool) {
	res = true
	s.JsonDb.Clients.Range(func(key, value interface{}) bool {
		v := value.(*Client)
		if v.VerifyKey == vkey && v.Id != id {
			res = false
			return false
		}
		return true
	})
	return res
}

func (s *DbUtils) VerifyUserName(username string, id int) (res bool) {
	res = true
	s.JsonDb.Clients.Range(func(key, value interface{}) bool {
		v := value.(*Client)
		if v.WebUserName == username && v.Id != id {
			res = false
			return false
		}
		return true
	})
	return res
}

// UpdateClient stores t. Its rate limiter is only created when missing:
// callers pass the live client, and replacing a running limiter leaked its
// ticker goroutine on every IP-whitelist authorisation.
func (s *DbUtils) UpdateClient(t *Client) error {
	s.JsonDb.Clients.Store(t.Id, t)
	if t.Rate == nil {
		if t.RateLimit > 0 {
			t.Rate = rate.NewRate(int64(t.RateLimit * 1024))
		} else {
			t.Rate = rate.NewRate(int64((2 << 23) * 1024))
		}
		t.Rate.Start()
	}
	return nil
}

func (s *DbUtils) IsPubClient(id int) bool {
	client, err := s.GetClient(id)
	if err == nil {
		return client.NoDisplay
	}
	return false
}

func (s *DbUtils) GetClient(id int) (c *Client, err error) {
	if v, ok := s.JsonDb.Clients.Load(id); ok {
		c = v.(*Client)
		return
	}
	err = errors.New("未找到客户端")
	return
}

func (s *DbUtils) GetGlobal() (c *Glob) {
	return s.JsonDb.Global
}

func (s *DbUtils) GetClientIdByVkey(vkey string) (id int, err error) {
	var exist bool
	s.JsonDb.Clients.Range(func(key, value interface{}) bool {
		v := value.(*Client)
		if crypt.Md5(v.VerifyKey) == vkey {
			exist = true
			id = v.Id
			return false
		}
		return true
	})
	if exist {
		return
	}
	err = errors.New("未找到客户端")
	return
}

func (s *DbUtils) GetClientByVkey(vkey string) (c *Client, err error) {
	var exist bool
	s.JsonDb.Clients.Range(func(key, value interface{}) bool {
		v := value.(*Client)
		if fmt.Sprintf("%x", md5.Sum([]byte(v.VerifyKey))) == vkey {
			exist = true
			c = v
			return false
		}
		return true
	})
	if exist {
		return
	}
	err = errors.New("未找到客户端")
	return
}

func (s *DbUtils) GetHostById(id int) (h *Host, err error) {
	if v, ok := s.JsonDb.Hosts.Load(id); ok {
		h = v.(*Host)
		return
	}
	err = errors.New("The host could not be parsed")
	return
}

// get key by host from x
// hostMatch reports whether pattern (an exact host, "*.suffix" or the "*"
// catch-all) matches host, and how specific the match is: exact hosts beat any
// wildcard and longer wildcard suffixes beat shorter ones.
func hostMatch(pattern, host string) (bool, int) {
	switch {
	case pattern == host:
		return true, math.MaxInt32
	case pattern == "*":
		return true, 0
	case strings.HasPrefix(pattern, "*."):
		suffix := pattern[1:]
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix), len(suffix)
	case strings.Contains(pattern, "*"):
		// Other wildcard shapes keep the historical substring match, ranked last.
		return strings.Contains(host, strings.Replace(pattern, "*", "", -1)), 1
	}
	return false, 0
}

// GetInfoByHost routes a request: hosts whose location prefixes the request
// URI compete on host specificity first, then on location length, so a
// wildcard with a long location cannot capture paths of an exact host.
func (s *DbUtils) GetInfoByHost(host string, r *http.Request) (h *Host, err error) {
	host = common.GetIpByAddr(host)
	bestSpec, bestLoc := -1, -1
	s.JsonDb.Hosts.Range(func(key, value interface{}) bool {
		v := value.(*Host)
		if v.IsClose || (v.Scheme != "all" && v.Scheme != r.URL.Scheme) {
			return true
		}
		ok, spec := hostMatch(v.Host, host)
		if !ok {
			return true
		}
		loc := normalizeHostLocation(v.Location)
		// "*" means SNI-based HTTPS lookup where the URI is unknown.
		if r.RequestURI != "*" && !strings.HasPrefix(r.RequestURI, loc) {
			return true
		}
		if spec > bestSpec || (spec == bestSpec && len(loc) > bestLoc) {
			h, bestSpec, bestLoc = v, spec, len(loc)
		}
		return true
	})
	if h != nil {
		return
	}
	err = errors.New("The host could not be parsed")
	return
}

// hostsOverlap reports whether two host patterns can match a common name.
func hostsOverlap(a, b string) bool {
	if a == b || a == "*" || b == "*" {
		return true
	}
	if ok, _ := hostMatch(a, b); ok && !strings.Contains(b, "*") {
		return true
	}
	if ok, _ := hostMatch(b, a); ok && !strings.Contains(a, "*") {
		return true
	}
	if strings.HasPrefix(a, "*.") && strings.HasPrefix(b, "*.") {
		return strings.HasSuffix(a[1:], b[1:]) || strings.HasSuffix(b[1:], a[1:])
	}
	return false
}

// HostConflictsWithOtherClient reports whether h overlaps a host of another
// client, paused hosts included, so clients cannot take over each other's
// domains or paths.
func (s *DbUtils) HostConflictsWithOtherClient(h *Host) (conflict bool) {
	s.JsonDb.Hosts.Range(func(key, value interface{}) bool {
		v := value.(*Host)
		if v.Id == h.Id || v.Client == nil || h.Client == nil || v.Client.Id == h.Client.Id {
			return true
		}
		if hostsOverlap(v.Host, h.Host) {
			conflict = true
			return false
		}
		return true
	})
	return
}
