package file

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/astaxie/beego/logs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/rate"
)

func NewJsonDb(runPath string) *JsonDb {
	return &JsonDb{
		RunPath:        runPath,
		TaskFilePath:   filepath.Join(runPath, "conf", "tasks.json"),
		HostFilePath:   filepath.Join(runPath, "conf", "hosts.json"),
		ClientFilePath: filepath.Join(runPath, "conf", "clients.json"),
		GlobalFilePath: filepath.Join(runPath, "conf", "global.json"),
	}
}

type JsonDb struct {
	Tasks            sync.Map
	Hosts            sync.Map
	HostsTmp         sync.Map
	Clients          sync.Map
	Global           *Glob
	RunPath          string
	ClientIncreaseId int32  //client increased id
	TaskIncreaseId   int32  //task increased id
	HostIncreaseId   int32  //host increased id
	TaskFilePath     string //task file path
	HostFilePath     string //host file path
	ClientFilePath   string //client file path
	GlobalFilePath   string //global file path
	GlobalLoadErr    error  //set when global file exists but cannot be parsed
}

func (s *JsonDb) LoadTaskFromJsonFile() {
	loadSyncMapFromFile(s.TaskFilePath, func(v string) bool {
		var err error
		post := new(Tunnel)
		if json.Unmarshal([]byte(v), &post) != nil || post == nil || post.Client == nil {
			return false
		}
		if post.Client, err = s.GetClient(post.Client.Id); err != nil {
			return false
		}
		if post.Target == nil {
			post.Target = new(Target)
		}
		if post.Flow == nil {
			post.Flow = new(Flow)
		}
		s.Tasks.Store(post.Id, post)
		if post.Id > int(s.TaskIncreaseId) {
			s.TaskIncreaseId = int32(post.Id)
		}
		return true
	})
}

func (s *JsonDb) LoadClientFromJsonFile() {
	loadSyncMapFromFile(s.ClientFilePath, func(v string) bool {
		post := new(Client)
		if json.Unmarshal([]byte(v), &post) != nil || post == nil {
			return false
		}
		if post.Cnf == nil {
			post.Cnf = new(Config)
		}
		if post.Flow == nil {
			post.Flow = new(Flow)
		}
		if post.RateLimit > 0 {
			post.Rate = rate.NewRate(int64(post.RateLimit * 1024))
		} else {
			post.Rate = rate.NewRate((2 << 23) * 1024)
		}
		post.Rate.Start()
		post.NowConn = 0
		s.Clients.Store(post.Id, post)
		if post.Id > int(s.ClientIncreaseId) {
			s.ClientIncreaseId = int32(post.Id)
		}
		return true
	})
}

func (s *JsonDb) LoadHostFromJsonFile() {
	loadSyncMapFromFile(s.HostFilePath, func(v string) bool {
		var err error
		post := new(Host)
		if json.Unmarshal([]byte(v), &post) != nil || post == nil || post.Client == nil {
			return false
		}
		if post.Client, err = s.GetClient(post.Client.Id); err != nil {
			return false
		}
		if post.Target == nil {
			post.Target = new(Target)
		}
		if post.Flow == nil {
			post.Flow = new(Flow)
		}
		s.Hosts.Store(post.Id, post)
		if post.Id > int(s.HostIncreaseId) {
			s.HostIncreaseId = int32(post.Id)
		}
		return true
	})
}

// LoadGlobalFromJsonFile leaves GlobalLoadErr set when the file exists but is
// not a JSON object, so that nothing overwrites the only copy of the settings.
func (s *JsonDb) LoadGlobalFromJsonFile() {
	s.GlobalLoadErr = nil
	loadSyncMapFromFileWithSingleJson(s.GlobalFilePath, func(v string) {
		post := new(Glob)
		if err := json.Unmarshal([]byte(v), &post); err != nil {
			s.GlobalLoadErr = fmt.Errorf("global settings file %s is corrupt: %v; fix or remove it and restart, it was left untouched", s.GlobalFilePath, err)
			return
		}
		if post == nil {
			s.GlobalLoadErr = fmt.Errorf("global settings file %s is corrupt: content is JSON null; fix or remove it and restart, it was left untouched", s.GlobalFilePath)
			return
		}
		s.Global = post
	})
}

func (s *JsonDb) GetClient(id int) (c *Client, err error) {
	if v, ok := s.Clients.Load(id); ok {
		c = v.(*Client)
		return
	}
	err = errors.New("未找到客户端")
	return
}

var hostLock sync.Mutex

func (s *JsonDb) StoreHostToJsonFile() {
	hostLock.Lock()
	storeSyncMapToFile(&s.Hosts, s.HostFilePath)
	hostLock.Unlock()
}

var taskLock sync.Mutex

func (s *JsonDb) StoreTasksToJsonFile() {
	taskLock.Lock()
	storeSyncMapToFile(&s.Tasks, s.TaskFilePath)
	taskLock.Unlock()
}

var clientLock sync.Mutex

func (s *JsonDb) StoreClientsToJsonFile() {
	clientLock.Lock()
	storeSyncMapToFile(&s.Clients, s.ClientFilePath)
	clientLock.Unlock()
}

var globalLock sync.Mutex

func (s *JsonDb) StoreGlobalToJsonFile() {
	if s.GlobalLoadErr != nil {
		logs.Error("store global to file: refusing to overwrite %s: %v", s.GlobalFilePath, s.GlobalLoadErr)
		return
	}
	globalLock.Lock()
	storeGlobalToFile(s.Global, s.GlobalFilePath)
	globalLock.Unlock()
}

func (s *JsonDb) GetClientId() int32 {
	return atomic.AddInt32(&s.ClientIncreaseId, 1)
}

func (s *JsonDb) GetTaskId() int32 {
	return atomic.AddInt32(&s.TaskIncreaseId, 1)
}

func (s *JsonDb) GetHostId() int32 {
	return atomic.AddInt32(&s.HostIncreaseId, 1)
}

// loadSyncMapFromFile feeds each stored record to f, which reports whether it
// could be loaded. If any record fails, the original file is backed up first:
// the next periodic save rewrites it with only the records that loaded.
func loadSyncMapFromFile(filePath string, f func(value string) bool) {
	if !common.FileExists(filePath) {
		return
	}
	b, err := common.ReadAllFromFile(filePath)
	if err != nil {
		panic(err)
	}
	bad := 0
	for _, v := range strings.Split(string(b), "\n"+common.CONN_DATA_SEQ) {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if !f(v) {
			bad++
		}
	}
	if bad > 0 {
		backup := fmt.Sprintf("%s.corrupt-%d", filePath, time.Now().UnixNano())
		if err := os.WriteFile(backup, b, 0600); err != nil {
			logs.Error("%s: %d record(s) could not be loaded and the backup failed: %v", filePath, bad, err)
			return
		}
		logs.Error("%s: %d record(s) could not be loaded; the original file was saved to %s", filePath, bad, backup)
	}
}

func loadSyncMapFromFileWithSingleJson(filePath string, f func(value string)) {
	if !common.FileExists(filePath) {
		return
	}

	b, err := common.ReadAllFromFile(filePath)
	if err != nil {
		panic(err)
	}

	f(string(b))
}

func storeSyncMapToFile(m *sync.Map, filePath string) {
	file, err := os.Create(filePath + ".tmp")
	// first create a temporary file to store
	if err != nil {
		logs.Error("store to file: create tmp file error: %v", err)
		return
	}
	defer func() {
		file.Close()
		os.Remove(filePath + ".tmp")
	}()
	var writeErr bool
	m.Range(func(key, value interface{}) bool {
		var b []byte
		var err error
		switch value.(type) {
		case *Tunnel:
			obj := value.(*Tunnel)
			if obj.NoStore {
				return true
			}
			b, err = json.Marshal(obj)
		case *Host:
			obj := value.(*Host)
			if obj.NoStore {
				return true
			}
			b, err = json.Marshal(obj)
		case *Client:
			obj := value.(*Client)
			if obj.NoStore {
				return true
			}
			b, err = json.Marshal(obj)
		default:
			return true
		}
		if err != nil {
			return true
		}
		_, err = file.Write(b)
		if err != nil {
			logs.Error("store to file: write error: %v", err)
			writeErr = true
			return false
		}
		_, err = file.Write([]byte("\n" + common.CONN_DATA_SEQ))
		if err != nil {
			logs.Error("store to file: write separator error: %v", err)
			writeErr = true
			return false
		}
		return true
	})
	if writeErr {
		return
	}
	_ = file.Sync()
	_ = file.Close()
	err = os.Rename(filePath+".tmp", filePath)
	if err != nil {
		logs.Error(err, "store to file err, data will lost")
	}
}

func storeGlobalToFile(m *Glob, filePath string) {
	file, err := os.Create(filePath + ".tmp")
	// first create a temporary file to store
	if err != nil {
		logs.Error("store global to file: create tmp file error: %v", err)
		return
	}
	defer func() {
		file.Close()
		os.Remove(filePath + ".tmp")
	}()

	var b []byte
	b, err = json.Marshal(m)
	if err != nil {
		logs.Error("store global to file: marshal error: %v", err)
		return
	}
	_, err = file.Write(b)
	if err != nil {
		logs.Error("store global to file: write error: %v", err)
		return
	}
	_ = file.Sync()
	_ = file.Close()
	err = os.Rename(filePath+".tmp", filePath)
	if err != nil {
		logs.Error(err, "store to file err, data will lost")
	}
}
