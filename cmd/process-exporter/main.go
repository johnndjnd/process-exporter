package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ncabatoff/fakescraper"
	common "github.com/ncabatoff/process-exporter"
	"github.com/ncabatoff/process-exporter/collector"
	"github.com/ncabatoff/process-exporter/config"
	"github.com/prometheus/client_golang/prometheus"
	verCollector "github.com/prometheus/client_golang/prometheus/collectors/version"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/promlog"
	promVersion "github.com/prometheus/common/version"
	"github.com/prometheus/exporter-toolkit/web"
)

// Version is set at build time use ldflags.
var version string

func printManual() {
	fmt.Print(`Usage:
  process-exporter [options] -config.path filename.yml

or 

  process-exporter [options] -procnames name1,...,nameN [-namemapping k1,v1,...,kN,vN]

The recommended option is to use a config file, but for convenience and
backwards compatibility the -procnames/-namemapping options exist as an
alternative.
 
The -children option (default:true) makes it so that any process that otherwise
isn't part of its own group becomes part of the first group found (if any) when
walking the process tree upwards.  In other words, resource usage of
subprocesses is added to their parent's usage unless the subprocess identifies
as a different group name.

Command-line process selection (procnames/namemapping):

  Every process not in the procnames list is ignored.  Otherwise, all processes
  found are reported on as a group based on the process name they share. 
  Here 'process name' refers to the value found in the second field of
  /proc/<pid>/stat, which is truncated at 15 chars.

  The -namemapping option allows assigning a group name based on a combination of
  the process name and command line.  For example, using 

    -namemapping "python2,([^/]+)\.py,java,-jar\s+([^/]+).jar" 

  will make it so that each different python2 and java -jar invocation will be
  tracked with distinct metrics.  Processes whose remapped name is absent from
  the procnames list will be ignored.  Here's an example that I run on my home
  machine (Ubuntu Xenian):

    process-exporter -namemapping "upstart,(--user)" \
      -procnames chromium-browse,bash,prometheus,prombench,gvim,upstart:-user

  Since it appears that upstart --user is the parent process of my X11 session,
  this will make all apps I start count against it, unless they're one of the
  others named explicitly with -procnames.

Config file process selection (filename.yml):

  See README.md.
` + "\n")

}

type (
	prefixRegex struct {
		prefix string
		regex  *regexp.Regexp
	}

	nameMapperRegex struct {
		mapping map[string]*prefixRegex
	}
)

func (nmr *nameMapperRegex) String() string {
	return fmt.Sprintf("%+v", nmr.mapping)
}

// Create a nameMapperRegex based on a string given as the -namemapper argument.
func parseNameMapper(s string) (*nameMapperRegex, error) {
	mapper := make(map[string]*prefixRegex)
	if s == "" {
		return &nameMapperRegex{mapper}, nil
	}

	toks := strings.Split(s, ",")
	if len(toks)%2 == 1 {
		return nil, fmt.Errorf("bad namemapper: odd number of tokens")
	}

	for i, tok := range toks {
		if tok == "" {
			return nil, fmt.Errorf("bad namemapper: token %d is empty", i)
		}
		if i%2 == 1 {
			name, regexstr := toks[i-1], tok
			matchName := name
			prefix := name + ":"

			if r, err := regexp.Compile(regexstr); err != nil {
				return nil, fmt.Errorf("error compiling regexp '%s': %v", regexstr, err)
			} else {
				mapper[matchName] = &prefixRegex{prefix: prefix, regex: r}
			}
		}
	}

	return &nameMapperRegex{mapper}, nil
}

func (nmr *nameMapperRegex) MatchAndName(nacl common.ProcAttributes) (bool, string) {
	if pregex, ok := nmr.mapping[nacl.Name]; ok {
		if pregex == nil {
			return true, nacl.Name
		}
		matches := pregex.regex.FindStringSubmatch(strings.Join(nacl.Cmdline, " "))
		if len(matches) > 1 {
			for _, matchstr := range matches[1:] {
				if matchstr != "" {
					return true, pregex.prefix + matchstr
				}
			}
		}
	}

	return false, ""
}

func init() {
	promVersion.Version = version
	prometheus.MustRegister(verCollector.NewCollector("process_exporter"))
}

func main() {
	var (
		listenAddress = flag.String("web.listen-address", ":9256",
			"Address on which to expose metrics and web interface.")
		metricsPath = flag.String("web.telemetry-path", "/metrics",
			"Path under which to expose metrics.")
		onceToStdoutDelay = flag.Duration("once-to-stdout-delay", 0,
			"Don't bind, just wait this much time, print the metrics once to stdout, and exit")
		procNames = flag.String("procnames", "",
			"comma-separated list of process names to monitor")
		procfsPath = flag.String("procfs", "/proc",
			"path to read proc data from")
		nameMapping = flag.String("namemapping", "",
			"comma-separated list, alternating process name and capturing regex to apply to cmdline")
		children = flag.Bool("children", true,
			"if a proc is tracked, track with it any children that aren't part of their own group")
		threads = flag.Bool("threads", true,
			"report on per-threadname metrics as well")
		smaps = flag.Bool("gather-smaps", true,
			"gather metrics from smaps file, which contains proportional resident memory size")
		man = flag.Bool("man", false,
			"print manual")
		configPath = flag.String("config.path", "",
			"path to YAML config file")
		tradeConfigPath = flag.String("trade.config.path", "",
			"path to YAML config file")
		tlsConfigFile = flag.String("web.config.file", "",
			"path to YAML web config file")
		recheck = flag.Bool("recheck", false,
			"recheck process names on each scrape")
		recheckTimeLimit = flag.Duration("recheck-with-time-limit", 0,
			"recheck processes only this much time after their start, but no longer.")
		debug = flag.Bool("debug", false,
			"log debugging information to stdout")
		showVersion = flag.Bool("version", false,
			"print version information and exit")
		removeEmptyGroups = flag.Bool("remove-empty-groups", false, "forget process groups with no processes")
		reloadConfig      = flag.String("config.reload", "",
			"send reload request to running process-exporter via unix socket and exit: -config.reload path/to/config.yml")
		tradeReloadConfig = flag.String("trade.config.reload", "",
			"send reload request to running process-exporter via unix socket and exit: -config.reload path/to/config.yml")
		sendFixedData = flag.Int("send.fixed.metrics", 0,
			"send fixed data to the process-exporter")
		needWorker = flag.Bool("need_worker", true, "是否需要监控worker进程，默认true")
	)
	flag.Parse()

	socketPath := filepath.Join(os.TempDir(), "process-exporter.sock")

	if *reloadConfig != "" {
		conn, err := net.Dial("unix", socketPath)
		if err != nil {
			log.Fatalf("failed to connect to running process-exporter (socket %s): %v", socketPath, err)
		}
		defer conn.Close()
		_, err = conn.Write([]byte("reloadnormal:" + *reloadConfig + "\n"))
		if err != nil {
			log.Fatalf("failed to send reload command: %v", err)
		}
		resp, _ := bufio.NewReader(conn).ReadString('\n')
		fmt.Print(resp)
		return
	}

	if *tradeReloadConfig != "" {
		conn, err := net.Dial("unix", socketPath)
		if err != nil {
			log.Fatalf("failed to connect to running process-exporter (socket %s): %v", socketPath, err)
		}
		defer conn.Close()
		_, err = conn.Write([]byte("reloadtrade:" + *tradeReloadConfig + "\n"))
		if err != nil {
			log.Fatalf("failed to send reload command: %v", err)
		}
		resp, _ := bufio.NewReader(conn).ReadString('\n')
		fmt.Print(resp)
		return
	}

	if *sendFixedData != 0 {
		conn, err := net.Dial("unix", socketPath)
		if err != nil {
			log.Fatalf("failed to connect to running process-exporter (socket %s): %v", socketPath, err)
		}
		defer conn.Close()
		message := fmt.Sprintf("sendFixedData: %d\n", *sendFixedData)
		_, err = conn.Write([]byte(message))
		if err != nil {
			log.Fatalf("failed to send reload command: %v", err)
		}
		resp, _ := bufio.NewReader(conn).ReadString('\n')
		fmt.Print(resp)
		return
	}

	promlogConfig := &promlog.Config{}
	logger := promlog.New(promlogConfig)

	if *showVersion {
		fmt.Printf("%s\n", promVersion.Print("process-exporter"))
		os.Exit(0)
	}

	if *man {
		printManual()
		return
	}

	var matchnamer common.MatchNamer
	var firstMatcher config.FirstMatcher
	if *configPath != "" || *tradeConfigPath != "" {
		if *nameMapping != "" || *procNames != "" {
			log.Fatalf("-config.path cannot be used with -namemapping or -procnames")
		}

		cfg, err := config.ReadFile(*configPath, *tradeConfigPath, *debug)
		if err != nil {
			log.Fatalf("error reading config file %q: %v", *configPath, err)
		}
		log.Printf("Reading metrics from %s based on %q", *procfsPath, *configPath)

		// 根据need_worker参数决定是否监控worker
		if !*needWorker {
			cfg.MatchNamers.Workers = nil
		}
		matchnamer = cfg.MatchNamers
		firstMatcher = cfg.MatchNamers
		if *debug {
			log.Printf("using config matchnamer: %v", cfg.MatchNamers)
		}
	} else {
		namemapper, err := parseNameMapper(*nameMapping)
		if err != nil {
			log.Fatalf("Error parsing -namemapping argument '%s': %v", *nameMapping, err)
		}

		var names []string
		for _, s := range strings.Split(*procNames, ",") {
			if s != "" {
				if _, ok := namemapper.mapping[s]; !ok {
					namemapper.mapping[s] = nil
				}
				names = append(names, s)
			}
		}

		log.Printf("Reading metrics from %s for procnames: %v", *procfsPath, names)
		if *debug {
			log.Printf("using cmdline matchnamer: %v", namemapper)
		}
		matchnamer = namemapper
	}

	if *recheckTimeLimit != 0 {
		*recheck = true
	}

	pc, err := collector.NewProcessCollector(
		collector.ProcessCollectorOption{
			ProcFSPath:        *procfsPath,
			Children:          *children,
			Threads:           *threads,
			GatherSMaps:       *smaps,
			Namer:             matchnamer,
			Recheck:           *recheck,
			RecheckTimeLimit:  *recheckTimeLimit,
			Debug:             *debug,
			RemoveEmptyGroups: *removeEmptyGroups,
		}, firstMatcher,
	)
	if err != nil {
		log.Fatalf("Error initializing: %v", err)
	}

	prometheus.MustRegister(pc)

	var (
		pcLock sync.Mutex
		done   = make(chan struct{})
	)

	// 可复用的重载函数（从指定路径读取配置并替换 collector）
	reloadFrom := func(arg string, cfgPath *string, tradeCfgPath *string, isNormalConfig bool) error {
		if arg == "" {
			return fmt.Errorf("no config path provided")
		}
		log.Printf("reloading config %s", arg)
		cfg, err := config.ReadArg(arg, cfgPath, tradeCfgPath, *debug, isNormalConfig)
		if err != nil {
			return fmt.Errorf("error reading config file %q: %v", *cfgPath, err)
		}
		matchnamer = cfg.MatchNamers
		firstMatcher := cfg.MatchNamers
		newPc, err := collector.NewProcessCollector(
			collector.ProcessCollectorOption{
				ProcFSPath:        *procfsPath,
				Children:          *children,
				Threads:           *threads,
				GatherSMaps:       *smaps,
				Namer:             matchnamer,
				Recheck:           *recheck,
				RecheckTimeLimit:  *recheckTimeLimit,
				Debug:             *debug,
				RemoveEmptyGroups: *removeEmptyGroups,
			}, firstMatcher,
		)
		if err != nil {
			return fmt.Errorf("error creating collector from new config: %v", err)
		}

		pcLock.Lock()
		defer pcLock.Unlock()

		prometheus.Unregister(pc)
		if err := prometheus.Register(newPc); err != nil {
			// 注册失败 - 尝试恢复旧 collector 并返回错误
			_ = prometheus.Register(pc) // 忽略错误
			return fmt.Errorf("failed to register new collector: %v", err)
		}
		pc = newPc
		log.Printf("config reloaded and collector replaced")
		return nil
	}

	if *onceToStdoutDelay != 0 {
		// We throw away the first result because that first collection primes the pump, and
		// otherwise we won't see our counter metrics.  This is specific to the implementation
		// of NamedProcessCollector.Collect().
		fscraper := fakescraper.NewFakeScraper()
		fscraper.Scrape()
		time.Sleep(*onceToStdoutDelay)
		fmt.Print(fscraper.Scrape())
		return
	}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)

	http.Handle(*metricsPath, promhttp.Handler())

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html>
			<head><title>Named Process Exporter</title></head>
			<body>
			<h1>Named Process Exporter</h1>
			<p><a href="` + *metricsPath + `">Metrics</a></p>
			</body>
			</html>`))
	})
	server := &http.Server{Addr: *listenAddress}

	go func() {
		<-sigs
		log.Printf("Shutting down the server\n")

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := server.Shutdown(ctx); err != nil {
			log.Fatalf("Server Shutdown Failed: %v", err)
		}
		// 通知命令监听 goroutine 退出
		close(done)
	}()

	// 启动 unix socket 命令监听（/tmp/process-exporter.sock），接收 reload:<path>\n
	go func() {
		socketPath := filepath.Join(os.TempDir(), "process-exporter.sock")
		if _, err := os.Stat(socketPath); err == nil {
			if conn, err := net.DialTimeout("unix", socketPath, 200*time.Millisecond); err == nil {
				_ = conn.Close()
				log.Printf("command socket already active at %s; another instance is running, skip starting command listener", socketPath)
				return
			}
			_ = os.Remove(socketPath)
		}
		l, err := net.Listen("unix", socketPath)
		_ = os.Chmod(socketPath, 0600)
		if err != nil {
			log.Printf("warning: cannot start command socket listener: %v", err)
			return
		}
		defer func() {
			l.Close()
			_ = os.Remove(socketPath)
		}()

		for {
			conn, err := l.Accept()
			if err != nil {
				select {
				case <-done:
					return
				default:
					log.Printf("socket accept error: %v", err)
					continue
				}
			}
			go func(c net.Conn) {
				defer c.Close()
				reader := bufio.NewReader(c)
				line, err := reader.ReadString('\n')
				if err != nil {
					c.Write([]byte("error: failed to read command\n"))
					return
				}
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "reloadnormal:") {
					arg := strings.TrimPrefix(line, "reloadnormal:")
					if arg == "" {
						arg = *configPath
					}
					if err := reloadFrom(arg, configPath, tradeConfigPath, true); err != nil {
						c.Write([]byte("error: " + err.Error() + "\n"))
					} else {
						c.Write([]byte("ok\n"))
					}
				} else if strings.HasPrefix(line, "reloadtrade:") {
					arg := strings.TrimPrefix(line, "reloadtrade:")
					if arg == "" {
						arg = *tradeConfigPath
					}
					if err := reloadFrom(arg, configPath, tradeConfigPath, false); err != nil {
						c.Write([]byte("error: " + err.Error() + "\n"))
					} else {
						c.Write([]byte("ok\n"))
					}
				} else if strings.HasPrefix(line, "sendFixedData: ") {
					arg := strings.TrimPrefix(line, "sendFixedData: ")
					minutes, err := strconv.Atoi(arg)
					if err != nil {
						// 处理错误
						log.Printf("无效的时间参数: %v", err)
						return
					}
					duration := time.Duration(minutes) * time.Minute

					collector.SetSendFixData(duration)
					c.Write([]byte("ok\n"))
				} else {
					c.Write([]byte("error: unknown command\n"))
				}
			}(conn)
		}
	}()

	if err := web.ListenAndServe(server, &web.FlagConfig{
		WebListenAddresses: &[]string{*listenAddress},
		WebConfigFile:      tlsConfigFile,
	}, logger); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Failed to start the server: %v", err)
		os.Exit(1)
	}

}
