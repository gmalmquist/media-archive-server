package webserver

import (
  "gwen/archivemedia/storeutil"

  "github.com/google/uuid"
  "github.com/gammazero/deque"

	"fmt"
	"log"
	"net/http"
  "encoding/json"
  "errors"
  "io"
  "net/url"
  "os"
  "os/exec"
  "path/filepath"
  "slices"
  "strings"
  "sync"
  "time"
)

var MaxDownloadHistory int = 1000

type Config struct {
  Port int `json:"port"`
  Folder string `json:"media_folder"`
  BaseURL string `json:"media_baseurl"`
  CookieJar string `json:"cookie_jar"`
  DownloadBinary string `json:"dl_bin"`
  CookieMap map[string]string `json:"cookie_map"`
  MusicDomains []string `json:"music_domains"`
  NoSubs []string `json:"no_subs"`
  KeepQueryArgs map[string][]string `json:"keep_query_args"`
  StripQueryArgs map[string][]string `json:"strip_query_args"`
}

type ActiveDownload struct {
  UUID string `json:"uuid"`
  SourceURL string `json:"source_url"`
  ArchiveURL string `json:"archive_url"`
  Err string `json:"err"`
  StartedAt string `json:"started_at"`
  FinishedAt string `json:"finished_at"`
}

type DLC struct {
  Cmd *exec.Cmd
  Cookies string
}

func addAccessControl(w http.ResponseWriter, r *http.Request) {
   w.Header().Add("Access-Control-Allow-Origin", "*")
}

func isDomain(d string, domain string) bool {
  return d == domain || strings.HasSuffix(d, "." + domain)
}

func isAnyDomain(domain string, domains []string) bool {
  for _, d := range domains {
    if isDomain(domain, d) {
      return true
    }
  }
  return false
}

func (conf *Config) CookieFilepath(domain string, requireExists bool) string {
  cookie_file, ok := conf.CookieMap[domain]
  if !ok {
    cookie_file = domain
    for key, value := range conf.CookieMap {
      if isDomain(domain, key) {
        cookie_file = value
        break
      }
    }
  }

  if cookie_file != "" {
    cookie_path := filepath.Join(conf.CookieJar, cookie_file)
    if !requireExists {
      return cookie_path
    }
    if _, err := os.Stat(cookie_path); err == nil {
      return cookie_path
    }
  }

  return ""
}

func (conf *Config) DownloadCommand(u *url.URL) *DLC {
  cmd := exec.Command(
    conf.DownloadBinary,
  )
  dlc := &DLC{
    Cmd: cmd,
  }
  domain := u.Hostname()

  if !isAnyDomain(domain, conf.NoSubs) {
    cmd.Args = append(cmd.Args,
      "--write-subs",
      "--sub-langs",
      "all",
      "--embed-subs",
    )
  }

  cookie_path := conf.CookieFilepath(domain, true)
  if cookie_path != "" {
    dlc.Cookies = cookie_path
    cmd.Args = append(cmd.Args, "--cookies", "cookies.txt")
  }

  if isAnyDomain(domain, conf.MusicDomains) {
    cmd.Args = append(cmd.Args, "-x", "--audio-format", "mp3")
  }

  cmd.Args = append(cmd.Args, u.String())
  return dlc
}

func (conf *Config) Download(u *url.URL) (*url.URL, error) {
  base, err := url.Parse(conf.BaseURL)
  if err != nil {
    return nil, err
  }

  dlc := conf.DownloadCommand(u)
  cmd := dlc.Cmd

  tdir, err := os.MkdirTemp("", "archive")
  if err != nil {
    return nil, err
  }
  defer os.RemoveAll(tdir)

  if dlc.Cookies != "" {
    c, err := os.ReadFile(dlc.Cookies)
    if err != nil {
      return nil, errors.New(fmt.Sprintf("can't read cookies: %v", err))
    }
    err = os.WriteFile(filepath.Join(tdir, "cookies.txt"), c, 0600)
    if err != nil {
      return nil, errors.New(fmt.Sprintf("can't write cookies: %v", err))
    }
  }

  cmd.Dir = tdir

  stderr, err := cmd.StderrPipe()
  if err != nil {
    return nil, err
  }

  stdout, out := cmd.StdoutPipe()
  if out != nil {
    return nil, out
  }

  err = cmd.Start()
  if err != nil {
    return nil, err
  }

  outdata, _ := io.ReadAll(stdout)
  errdata, _ := io.ReadAll(stderr)

  err = cmd.Wait()
  if err != nil {
    return nil, errors.New(fmt.Sprintf(
      "out:<br>%s<br><br>err: %s<br><br>code: (%#v)",
      outdata, errdata, err,
    ))
  }

  entries, err := os.ReadDir(tdir)
  if err != nil {
    return nil, err
  }

  var res *url.URL
  for _, f := range entries {
    if f.Name() == "cookies.txt" {
      continue
    }
    tpath := filepath.Join(tdir, f.Name())
    r, err := os.Open(tpath)
    if err != nil {
      return nil, err
    }
    defer r.Close()

    ts := time.Now().Format("2006-01-02")
    name := fmt.Sprintf("%v %v", ts, f.Name())
    path := filepath.Join(conf.Folder, name)
    w, err := os.Create(path)
    if err != nil {
      return nil, err
    }
    defer w.Close()

    _, err = io.Copy(w, r)
    if err != nil {
      return nil, err
    }

    res = base.JoinPath(url.PathEscape(name))
  }

  return res, nil
}

func LoadConfig() (*Config, error) {
  data, err := os.ReadFile("conf.json")
  if err != nil {
    return nil, err
  }
  var conf Config
  err = json.Unmarshal(data, &conf)
  return &conf, err
}

type archiveRequest struct {
  URL string `json:"url"`
}

func Serve() error {
  config, err := LoadConfig()
  if err != nil {
    return err
  }

  downloads := map[string]*ActiveDownload{}
  dqueue := deque.Deque[string]{}
  dlock := sync.RWMutex{}
  dchan := make(chan *ActiveDownload, 1)

  go func() {
    for {
      d := <-dchan
      dlock.Lock()
      for len(downloads) > MaxDownloadHistory {
        k := dqueue.PopFront()
        delete(downloads, k)
      }
      downloads[d.UUID] = d
      dqueue.PushBack(d.UUID)
      dlock.Unlock()
    }
  }()

  http.HandleFunc("OPTIONS /", func(w http.ResponseWriter, r *http.Request) {
    addAccessControl(w, r)
    w.WriteHeader(200)
  })

  http.HandleFunc("HEAD /archive", func(w http.ResponseWriter, r *http.Request) {
    w.Header().Add("Access-Control-Allow-Origin", "*")
    w.WriteHeader(200)
  })

  http.HandleFunc("GET /status/{uuid}", func(w http.ResponseWriter, r *http.Request) {
    id := r.PathValue("uuid")
    dlock.RLock()
    download, ok := downloads[id]
    dlock.RUnlock()
    if !ok {
      storeutil.ReplyErr(404, err, w)
      return
    }
    storeutil.ReplyJson(map[string]any{
      "download": download,
    }, w)
  })

  http.HandleFunc("POST /cookies", func(w http.ResponseWriter, r *http.Request) {
    err := r.ParseMultipartForm(10 << 20)
    if err != nil {
      storeutil.ReplyErr(400, fmt.Sprintf("couldn't read form: %v", err), w)
      return
    }

    u, err := url.Parse(r.FormValue("url"))
    if err != nil {
      storeutil.ReplyErr(400, fmt.Sprintf("bad url %v", err), w)
      return
    }

    domain := u.Hostname()
    if domain == "" {
      storeutil.ReplyErr(400, "bad url", w)
      return
    }

    cookie_path := config.CookieFilepath(domain, false)
    if cookie_path == "" {
      storeutil.ReplyErr(400, "no cookie path for given domain", w)
      return
    }

    file, _, err := r.FormFile("cookies")
    if err != nil {
      storeutil.ReplyErr(400, fmt.Sprintf("couldn't read cookies: %v", err), w)
      return
    }
    defer file.Close()

    tdir, err := os.MkdirTemp("", "cooksdir")
    if err != nil {
      storeutil.ReplyErr(500, err, w)
      return
    }
    defer os.RemoveAll(tdir)

    path := filepath.Join(tdir, "cookies.txt")
    tf, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
    if err != nil {
        storeutil.ReplyErr(500, err, w)
        return
    }
    io.Copy(tf, file)
    tf.Close()

    tfr, err := os.Open(path)
    if err != nil {
        storeutil.ReplyErr(500, err, w)
        return
    }
    defer tfr.Close()

    out, err := os.Create(cookie_path)
    defer out.Close()
    io.Copy(out, tfr)
  })

  http.HandleFunc("POST /archive", func(w http.ResponseWriter, r *http.Request) {
    addAccessControl(w, r)

    var req archiveRequest
    err := json.NewDecoder(r.Body).Decode(&req)
    if err != nil {
      storeutil.ReplyErr(400, err, w)
      return
    }

    if req.URL == "" {
      storeutil.ReplyErr(400, "missing url", w)
      return
    }

    u, err := url.Parse(req.URL)
    if err != nil {
      storeutil.ReplyErr(400, fmt.Sprintf("bad url %v", err), w)
      return
    }

    domain := u.Hostname()
    if domain == "" {
      storeutil.ReplyErr(400, "bad url", w)
      return
    }
    
    keepQuery := false
    for keepd, args := range config.KeepQueryArgs {
      if isDomain(domain, keepd) {
        keepQuery = true
        if len(args) > 0 {
          keys := []string{}
          q := u.Query()
          for k, _ := range q {
            keys = append(keys, k)
          }
          for _, k := range keys {
            if !slices.Contains(args, k) {
              q.Del(k)
            }
          }
          u.RawQuery = q.Encode()
        }
        break
      }
    }

    if keepQuery {
      for stripd, args := range config.StripQueryArgs {
        if isDomain(domain, stripd) {
          q := u.Query()
          for _, k := range args {
            q.Del(k)
          }
          u.RawQuery = q.Encode()
        }
      }
    } else {
      u.RawQuery = ""
    }

    download := &ActiveDownload{
      UUID: uuid.NewString(),
      SourceURL: u.String(),
    }

    dchan <- download

    go func() {
      download.StartedAt = time.Now().Format(time.RFC3339)
      archiveURL, err := config.Download(u)
      download.FinishedAt = time.Now().Format(time.RFC3339)
      if err != nil {
        download.Err = fmt.Sprintf("%v", err)
        return
      }
      download.ArchiveURL = archiveURL.String()
    }()

    storeutil.ReplyJson(map[string]any{
      "success": true,
      "download": download,
    }, w)
	})

  fs := http.FileServer(http.Dir("./www"))
  http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
    addAccessControl(w, r)
    fs.ServeHTTP(w, r)
  })

	fmt.Println("serving on port:", config.Port)
	log.Fatal(http.ListenAndServe(fmt.Sprintf(":%v", config.Port), nil))

	return nil
}

