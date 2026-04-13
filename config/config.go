package config

import (
	"bytes"
	"fmt"
	"io/ioutil"
	"log"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
	"time"

	common "github.com/ncabatoff/process-exporter"
	"gopkg.in/yaml.v2"
)

// 定义字符串常量
// 定义字符串常量
const (
	TradeAccsProc       = "trader"
	MarketDataProc      = "marketdata"
	StrategiesProc      = "strategy"
	SignalsProc         = "strategy"
	SignalWolverineProc = "strategy"
	WorkerProc          = "worker"
	TradeAccsPrefix     = "td-"
	MarketDataPrefix    = "md-"
	ShouldNotRunProc    = "should_not_run"
)

type (
	Matcher interface {
		// Match returns empty string for no match, or the group name on success.
		Match(common.ProcAttributes) bool
	}

	FirstMatcher struct {
		ConfigType      string
		Matchers        []common.MatchNamer
		TradeType       string
		TradeAccs       Matcher
		Marketdatas     Matcher
		Positions       []string
		Strategies      Matcher
		SignalType      string
		Signals         Matcher
		SignalWolverine Matcher
		Workers         Matcher
		ShouldNotRun    Matcher
	}

	commMatcher struct {
		comms map[string]struct{}
	}

	exeMatcher struct {
		exes map[string]string
	}

	CmdMatcher struct {
		cmd string
	}

	cmdlineMatcher struct {
		regexes  []*regexp.Regexp
		captures map[string]string
	}

	TradeAccsMatcher struct {
		tradeAccs map[string]string
	}
	MarketDataMatcher struct {
		marketData map[string]string
	}
	StrategyMatcher struct {
		strategies map[string]string
	}
	SignalMatcher struct {
		signals map[string]string
	}
	SignalWolverineMatcher struct {
		signals map[string]WolverineSignal
	}
	WorkerMatcher struct {
		workers string
	}
	ShouldNotRunMatcher struct {
		procs []string
	}

	AndMatcher []Matcher

	templateNamer struct {
		Template *template.Template
	}

	MatchNamer struct {
		AndMatcher
		templateNamer
	}

	TemplateParams struct {
		Cgroups   []string
		Comm      string
		ExeBase   string
		ExeFull   string
		Username  string
		PID       int
		StartTime time.Time
		Matches   map[string]string
	}
)

func (t *TradeAccsMatcher) List() map[string]string {
	if t == nil {
		return nil
	}
	return t.tradeAccs
}

func (t *MarketDataMatcher) List() map[string]string {
	if t == nil {
		return nil
	}
	return t.marketData
}

func (t *StrategyMatcher) List() map[string]string {
	if t == nil {
		return nil
	}
	return t.strategies
}

func (t *SignalMatcher) List() map[string]string {
	if t == nil {
		return nil
	}
	return t.signals
}

func (t *SignalWolverineMatcher) List() map[string]WolverineSignal {
	if t == nil {
		return nil
	}
	return t.signals
}

func (t *WorkerMatcher) GetString() string {
	if t == nil {
		return ""
	}
	return t.workers
}

func (c *cmdlineMatcher) String() string {
	return fmt.Sprintf("cmdlines: %+v", c.regexes)
}

func (c *CmdMatcher) String() string {
	return fmt.Sprintf("cmd: %+v", c.cmd)
}

func (c *CmdMatcher) GetCommand() string {
	return c.cmd
}

func (e *exeMatcher) String() string {
	return fmt.Sprintf("exes: %+v", e.exes)
}

func (c *commMatcher) String() string {
	var comms = make([]string, 0, len(c.comms))
	for cm := range c.comms {
		comms = append(comms, cm)
	}
	return fmt.Sprintf("comms: %+v", comms)
}

func (f *TradeAccsMatcher) String() string {
	return fmt.Sprintf("tradeAccs: %+v", f.tradeAccs)
}

func (f *MarketDataMatcher) String() string {
	return fmt.Sprintf("marketdatas: %+v", f.marketData)
}

func (f *StrategyMatcher) String() string {
	return fmt.Sprintf("strategies: %+v", f.strategies)
}

func (f *SignalMatcher) String() string {
	return fmt.Sprintf("signals: %+v", f.signals)
}

func (f *SignalWolverineMatcher) String() string {
	return fmt.Sprintf("signalWolverine: %+v", f.signals)
}

func (f *WorkerMatcher) String() string {
	return fmt.Sprintf("workers: %+v", f.workers)
}

func (f FirstMatcher) String() string {
	return fmt.Sprintf("%v,TradeMatchers: TradeType=%q Positions=%v SignalType=%q TradeAccsSet=%v MarketdatasSet=%v StrategiesSet=%v SignalsSet=%v SignalWolverineSet=%v WorkersSet=%v", f.Matchers,
		f.TradeType,
		f.Positions,
		f.SignalType,
		f.TradeAccs != nil,
		f.Marketdatas != nil,
		f.Strategies != nil,
		f.Signals != nil,
		f.SignalWolverine != nil,
		f.Workers != nil)
}

func (f FirstMatcher) MatchAndName(nacl common.ProcAttributes) (bool, string) {
	if nacl.Cmdline == nil || len(nacl.Cmdline) > 1 {
		base := filepath.Base(nacl.Cmdline[1])
		base = strings.TrimSuffix(base, filepath.Ext(base))
		if f.TradeAccs != nil && f.TradeAccs.Match(nacl) {
			return true, nacl.Cmdline[0] + ":" + base
		}
		if f.Marketdatas != nil && f.Marketdatas.Match(nacl) {
			return true, nacl.Cmdline[0] + ":" + base
		}
		if f.Strategies != nil && f.Strategies.Match(nacl) {
			return true, nacl.Cmdline[0] + ":" + base
		}
		if f.Signals != nil && f.Signals.Match(nacl) {
			return true, nacl.Cmdline[0] + ":" + base
		}
		if f.SignalWolverine != nil && f.SignalWolverine.Match(nacl) {
			return true, nacl.Cmdline[0] + ":" + base
		}
		if f.Workers != nil && f.Workers.Match(nacl) {
			return true, nacl.Cmdline[0] + ":" + base
		}
	}
	for _, m := range f.Matchers {
		if matched, name := m.MatchAndName(nacl); matched {
			return true, name
		}
	}
	if nacl.Cmdline == nil || len(nacl.Cmdline) > 1 {
		base := filepath.Base(nacl.Cmdline[1])
		base = strings.TrimSuffix(base, filepath.Ext(base))
		cmd0 := filepath.Base(nacl.Cmdline[0])
		cmd0 = strings.TrimSuffix(cmd0, filepath.Ext(cmd0))

		if cmd0 == TradeAccsProc || cmd0 == MarketDataProc || cmd0 == StrategiesProc || cmd0 == SignalsProc || cmd0 == SignalWolverineProc || cmd0 == WorkerProc {
			return true, ShouldNotRunProc + "  " + nacl.Cmdline[0] + ":" + base
		}
	}

	return false, ""
}

func (m *MatchNamer) String() string {
	return fmt.Sprintf("%+v", m.AndMatcher)
}

func (m *MatchNamer) MatchAndName(nacl common.ProcAttributes) (bool, string) {
	if !m.Match(nacl) {
		return false, ""
	}

	matches := make(map[string]string)
	for _, m := range m.AndMatcher {
		if mc, ok := m.(*cmdlineMatcher); ok {
			for k, v := range mc.captures {
				matches[k] = v
			}
		}
	}

	exebase, exefull := nacl.Name, nacl.Name
	if len(nacl.Cmdline) > 0 {
		exefull = nacl.Cmdline[0]
		exebase = filepath.Base(exefull)
	}

	var buf bytes.Buffer
	m.Template.Execute(&buf, &TemplateParams{
		Comm:      nacl.Name,
		Cgroups:   nacl.Cgroups,
		ExeBase:   exebase,
		ExeFull:   exefull,
		Matches:   matches,
		Username:  nacl.Username,
		PID:       nacl.PID,
		StartTime: nacl.StartTime,
	})
	return true, buf.String()
}

func (m *commMatcher) Match(nacl common.ProcAttributes) bool {
	_, found := m.comms[nacl.Name]
	return found
}

func (m *TradeAccsMatcher) Match(nacl common.ProcAttributes) bool {
	if filepath.Base(nacl.Cmdline[0]) != TradeAccsProc {
		return false
	}
	//获取cmdLine[1]去掉后缀最后的.XXX，如alice.tar.gz返回alice.tar
	accWithSuffix := filepath.Base(nacl.Cmdline[1])
	acc := strings.TrimSuffix(accWithSuffix, filepath.Ext(accWithSuffix))
	_, found := m.tradeAccs[TradeAccsProc+":"+acc]
	return found
}

func (m *MarketDataMatcher) Match(nacl common.ProcAttributes) bool {
	if filepath.Base(nacl.Cmdline[0]) != MarketDataProc {
		return false
	}
	md := filepath.Base(nacl.Cmdline[1])
	md = strings.TrimSuffix(md, filepath.Ext(md))
	_, found := m.marketData[MarketDataProc+":"+md]
	return found
}

func (m *StrategyMatcher) Match(nacl common.ProcAttributes) bool {
	if filepath.Base(nacl.Cmdline[0]) != StrategiesProc {
		return false
	}
	strategy := filepath.Base(nacl.Cmdline[1])
	strategy = strings.TrimSuffix(strategy, filepath.Ext(strategy))
	_, found := m.strategies[StrategiesProc+":"+strategy]
	return found
}

func (m *SignalMatcher) Match(nacl common.ProcAttributes) bool {
	if filepath.Base(nacl.Cmdline[0]) != SignalsProc {
		return false
	}
	signal := filepath.Base(nacl.Cmdline[1])
	signal = strings.TrimSuffix(signal, filepath.Ext(signal))
	_, found := m.signals[SignalsProc+":"+signal]
	return found
}

func (m *SignalWolverineMatcher) Match(nacl common.ProcAttributes) bool {
	if filepath.Base(nacl.Cmdline[0]) != SignalWolverineProc {
		return false
	}
	signal := filepath.Base(nacl.Cmdline[1])
	signal = strings.TrimSuffix(signal, filepath.Ext(signal))
	_, found := m.signals[SignalsProc+":"+signal]
	return found
}

func (m *WorkerMatcher) Match(nacl common.ProcAttributes) bool {
	if filepath.Base(nacl.Cmdline[0]) != WorkerProc {
		return false
	}
	worker := filepath.Base(nacl.Cmdline[1])
	worker = strings.TrimSuffix(worker, filepath.Ext(worker))
	return m.workers == WorkerProc+":"+worker
}

func (m *exeMatcher) Match(nacl common.ProcAttributes) bool {
	if len(nacl.Cmdline) == 0 {
		return false
	}
	thisbase := filepath.Base(nacl.Cmdline[0])
	fqpath, found := m.exes[thisbase]
	if !found {
		return false
	}
	if fqpath == "" {
		return true
	}

	return fqpath == nacl.Cmdline[0]
}

func (m *cmdlineMatcher) Match(nacl common.ProcAttributes) bool {
	if m.captures == nil {
		return false
	}
	for _, regex := range m.regexes {
		captures := regex.FindStringSubmatch(strings.Join(nacl.Cmdline, " "))

		subexpNames := regex.SubexpNames()
		if len(subexpNames) != len(captures) {
			return false
		}

		for i, name := range subexpNames {
			m.captures[name] = captures[i]
		}
	}
	return true
}

func (m *CmdMatcher) Match(nacl common.ProcAttributes) bool {
	if len(nacl.Cmdline) == 0 {
		return false
	}
	if m.cmd == strings.Join(nacl.Cmdline, " ") {
		return true
	}
	return false
}

func (m AndMatcher) Match(nacl common.ProcAttributes) bool {
	for _, matcher := range m {
		if !matcher.Match(nacl) {
			return false
		}
	}
	return true
}

type Config struct {
	MatchNamers FirstMatcher
}
type (
	root struct {
		Matchers        MatcherRules               `yaml:"process_names"`
		ConfigType      string                     `yaml:"config_type"`
		TradeType       string                     `yaml:"trade_type"`
		TradeAccs       []string                   `yaml:"trade_accs"`
		Marketdatas     []string                   `yaml:"marketdatas"`
		Positions       []string                   `yaml:"positions"`
		Strategies      []string                   `yaml:"strategies"`
		SignalType      string                     `yaml:"signal_type"`
		Signals         []string                   `yaml:"signals"`
		SignalWolverine map[string]WolverineSignal `yaml:"signal_wolverine"`
	}
)

func (c *Config) UnmarshalYAML(unmarshal func(v interface{}) error) error {

	var r root
	if err := unmarshal(&r); err != nil {
		return err
	}
	cfg, err := r.ToConfig()
	if err != nil {
		return err
	}
	*c = *cfg
	return nil
}

type MatcherGroup struct {
	Name         string   `yaml:"name"`
	CommRules    []string `yaml:"comm"`
	ExeRules     []string `yaml:"exe"`
	CmdlineRules []string `yaml:"cmdline"`
	CmdRules     string   `yaml:"cmd"`
}

type WolverineSignal struct {
	End       int `yaml:"end"`
	ColdStart int `yaml:"cold_start"`
}

type MatcherRules []MatcherGroup

func (r root) ToConfig() (*Config, error) {
	var cfg Config
	if r.TradeAccs != nil {
		exes := make(map[string]string)
		for _, e := range r.TradeAccs {
			exes[TradeAccsProc+":"+TradeAccsPrefix+e] = TradeAccsProc
		}
		cfg.MatchNamers.TradeAccs = &TradeAccsMatcher{tradeAccs: exes}
	}
	if r.Marketdatas != nil {
		exes := make(map[string]string)
		for _, e := range r.Marketdatas {
			exes[MarketDataProc+":"+MarketDataPrefix+e] = MarketDataProc
		}
		cfg.MatchNamers.Marketdatas = &MarketDataMatcher{marketData: exes}
	}
	if r.Strategies != nil {
		exes := make(map[string]string)
		for _, e := range r.Strategies {
			exes[StrategiesProc+":"+e] = StrategiesProc
		}
		cfg.MatchNamers.Strategies = &StrategyMatcher{strategies: exes}
	}
	if r.Signals != nil {
		exes := make(map[string]string)
		for _, e := range r.Signals {
			exes[SignalsProc+":"+e] = SignalsProc
		}
		cfg.MatchNamers.Signals = &SignalMatcher{signals: exes}
	}
	if r.SignalWolverine != nil {
		exes := make(map[string]WolverineSignal)
		for e, sw := range r.SignalWolverine {
			exes[SignalWolverineProc+":"+e] = sw
		}
		cfg.MatchNamers.SignalWolverine = &SignalWolverineMatcher{signals: exes}
	}

	cfg.MatchNamers.Workers = &WorkerMatcher{workers: WorkerProc + ":" + WorkerProc}
	cfg.MatchNamers.ConfigType = r.ConfigType
	cfg.MatchNamers.TradeType = r.TradeType
	cfg.MatchNamers.Positions = r.Positions
	cfg.MatchNamers.SignalType = r.SignalType

	for _, matcher := range r.Matchers {
		var matchers AndMatcher

		if matcher.CommRules != nil {
			comms := make(map[string]struct{})
			for _, c := range matcher.CommRules {
				comms[c] = struct{}{}
			}
			matchers = append(matchers, &commMatcher{comms})
		}
		if matcher.ExeRules != nil {
			exes := make(map[string]string)
			for _, e := range matcher.ExeRules {
				if strings.Contains(e, "/") {
					exes[filepath.Base(e)] = e
				} else {
					exes[e] = ""
				}
			}
			matchers = append(matchers, &exeMatcher{exes})
		}
		if matcher.CmdRules != "" {
			if strings.Contains(matcher.Name, "{{.Comm}}") || strings.Contains(matcher.Name, "{{.PID}}") || strings.Contains(matcher.Name, "{{.StartTime}}") || strings.Contains(matcher.Name, "{{.Matches.}}") || strings.Contains(matcher.Name, "{{.Username}}") || strings.Contains(matcher.Name, "{{.Cgroups}}") {
				return nil, fmt.Errorf("cmd name %q only able to contain {{.ExeBase}} or {{.ExeFull}}", matcher.Name)
			}
			matchers = append(matchers, &CmdMatcher{matcher.CmdRules})
		}
		if matcher.CmdlineRules != nil {
			var rs []*regexp.Regexp
			for _, c := range matcher.CmdlineRules {
				r, err := regexp.Compile(c)
				if err != nil {
					return nil, fmt.Errorf("bad cmdline regex %q: %v", c, err)
				}
				rs = append(rs, r)
			}
			matchers = append(matchers, &cmdlineMatcher{
				regexes:  rs,
				captures: make(map[string]string),
			})
		}
		if len(matchers) == 0 {
			return nil, fmt.Errorf("no matchers provided")
		}

		nametmpl := matcher.Name
		if nametmpl == "" {
			nametmpl = "{{.ExeBase}}"
		}
		tmpl := template.New("cmdname")
		tmpl, err := tmpl.Parse(nametmpl)
		if err != nil {
			return nil, fmt.Errorf("bad name template %q: %v", nametmpl, err)
		}

		matchNamer := &MatchNamer{matchers, templateNamer{tmpl}}
		cfg.MatchNamers.Matchers = append(cfg.MatchNamers.Matchers, matchNamer)
	}

	return &cfg, nil
}

// ReadRecipesFile opens the named file and extracts recipes from it.
func ReadFile(cfgpath string, tradeConfig string, debug bool) (*Config, error) {
	content := []byte{}
	tradeContent := []byte{}
	var err error
	if cfgpath != "" {
		content, err = ioutil.ReadFile(cfgpath)
		if err != nil {
			return nil, fmt.Errorf("error reading config file %q: %v", cfgpath, err)
		}
	}
	if tradeConfig != "" {
		tradeContent, err = ioutil.ReadFile(tradeConfig)
		if err != nil {
			return nil, fmt.Errorf("error reading trade config file %q: %v", tradeConfig, err)
		}
	}
	return GenConfig(string(content), string(tradeContent), debug)
}

func GenConfig(content string, tradeContent string, debug bool) (*Config, error) {
	if len(content) > 0 && len(tradeContent) > 0 {
		content += "\n"
	}
	content += tradeContent
	if debug {
		log.Printf("new contents:\n%s", content)
	}
	return GetConfig(content, debug)
}

// ReadRecipesFile opens the named file and extracts recipes from it.
func ReadArg(arg string, cfgpath *string, tradeConfig *string, debug bool, isNormalConfig bool) (*Config, error) {
	// content, err := ioutil.ReadFile(arg)
	// if err != nil {
	// 	return nil, fmt.Errorf("error reading config file %q: %v", *cfgpath, err)
	// }
	// var cfg Config
	// err = yaml.Unmarshal(content, &cfg)
	// if err != nil {
	// 	return nil, fmt.Errorf("error parsing config file %q: %v", *cfgpath, err)
	// }
	// switch cfg.MatchNamers.ConfigType {
	// case true:
	// 	*tradeConfig = arg
	// 	return ReadFile(*cfgpath, arg, debug)
	// case false:
	// 	*cfgpath = arg
	// 	return ReadFile(arg, *tradeConfig, debug)
	if isNormalConfig {
		*cfgpath = arg
		return ReadFile(arg, *tradeConfig, debug)
	} else {
		*tradeConfig = arg
		return ReadFile(*cfgpath, arg, debug)
	}
}

// GetConfig extracts Config from content by parsing it as YAML.
func GetConfig(content string, debug bool) (*Config, error) {
	var cfg Config
	err := yaml.Unmarshal([]byte(content), &cfg)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}
