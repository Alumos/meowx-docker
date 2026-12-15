// Package app：把设置、订阅、内核串起来（同 OpenWrt 版 meowx.init 的 start / reload / 定时任务）。
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Alumos/meowx-docker/agent/internal/core"
	"github.com/Alumos/meowx-docker/agent/internal/mesh"
	"github.com/Alumos/meowx-docker/agent/internal/runcfg"
	"github.com/Alumos/meowx-docker/agent/internal/store"
	"github.com/Alumos/meowx-docker/agent/internal/update"
)

type App struct {
	Version  string
	DataDir  string
	UIPath   string
	Settings *store.SettingsStore
	Profiles *store.ProfileStore
	Core     *core.Supervisor
	Log      *core.Ring
	Mesh     *mesh.Manager
	Update   *update.Updater
	Speed    *store.SpeedHistory // 网页「网络测速」的记录
	Board    *store.SpeedBoard   // 网页「网络测速」上传到测速榜的本机设置（同意与否、install_id）

	RuleSync *store.LocalRulesSync // 本地规则同步到主控的状态（localrules.go）

	applyMu   sync.Mutex
	lastError string

	UIPort string        // 网页 / 接口端口（内核的订阅变更回调打到这里），空 = 7899
	rt     realtimeState // 主控实时通道（realtime.go）
	pins   entryPinState // 本机固定的入口被自动回退（entrypin.go，内核经 hook 交来）
}

const apiListen = "127.0.0.1:9090"

func New(version, dataDir, coreBinary, tsBinDir, uiPath string) (*App, error) {
	log := core.NewRing(3000)
	settings, err := store.OpenSettings(dataDir)
	if err != nil {
		return nil, fmt.Errorf("读设置：%w", err)
	}
	profiles, err := store.OpenProfiles(filepath.Join(dataDir, "profiles"))
	if err != nil {
		return nil, fmt.Errorf("读订阅：%w", err)
	}
	profiles.Version = version
	a := &App{
		Version: version, DataDir: dataDir, UIPath: uiPath,
		Settings: settings, Profiles: profiles, Log: log,
		Speed: store.OpenSpeedHistory(filepath.Join(dataDir, "speedtest-history.json")),
		Board: store.OpenSpeedBoard(filepath.Join(dataDir, "speedboard.json")),
		Core: &core.Supervisor{
			Paths: core.Paths{
				Binary:  coreBinary,
				HomeDir: filepath.Join(dataDir, "run"),
				Panel:   filepath.Join(dataDir, "panel"),
			},
			API:    apiListen,
			Secret: loadSecret(filepath.Join(dataDir, "api-secret")),
			Log:    log,
		},
	}
	a.RuleSync = store.OpenLocalRulesSync(filepath.Join(dataDir, "local-rules-sync.json"))
	_ = os.MkdirAll(a.Core.Paths.HomeDir, 0o755)
	seedGeo(a.Core.Paths.HomeDir, log)
	// AkileCDN 白名单上一次的结果只留到控制服务重启（同 OpenWrt 版的内存盘）：重启后第一轮一定写
	_ = os.Remove(a.Core.Paths.AkileResultPath())
	a.Mesh = &mesh.Manager{
		Dir: filepath.Join(dataDir, "mesh"), Bin: tsBinDir, Core: a.Core, Log: log, Settings: settings,
		// 主控 / 中继域名变了：内核在跑就重载，把它们加进 fake-ip-filter（tailscaled 才拿得到真实地址）
		OnHostsChanged: func() {
			if a.Core.Status().Running {
				go func() { _ = a.Apply(context.Background()) }()
			}
		},
	}
	// 拉登录的主控的订阅时告诉主控白名单直连生效没有（X-MeowX-Mesh，规格 meshnet-whitelist-direct.md §B2）
	profiles.MeshHeader = func(p store.Profile) string {
		return store.MeshHeaderValue(p, a.panelHosts(), a.Mesh.DirectOn())
	}
	// 新订阅换上去之前用设置混进去、让内核试读（同 OpenWrt 版：按真实设置混入出完整配置再测）
	profiles.Validate = func(ctx context.Context, data []byte) error {
		if !a.Settings.Get().TestProfile {
			return nil
		}
		cfg, err := a.buildConfig(data)
		if err != nil {
			return err
		}
		return a.Core.Test(ctx, cfg)
	}
	return a, nil
}

// seedGeo：随包带的 geo 数据（/usr/share/meowx/geo）在内核工作目录里没有时复制过去——第一次启动不用连 GitHub；
// 已经有的（内核自动更新过的）不覆盖
func seedGeo(home string, log *core.Ring) {
	src := os.Getenv("MEOWX_GEO_DIR")
	if src == "" {
		src = "/usr/share/meowx/geo"
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return
	}
	for _, e := range entries {
		dst := filepath.Join(home, e.Name())
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err == nil && store.WriteFileAtomic(dst, data, 0o644) == nil {
			log.Add("agent", "放入随包的 "+e.Name())
		}
	}
}

// 内核外部控制的密钥：第一次生成、存在数据卷里
func loadSecret(path string) string {
	if b, err := os.ReadFile(path); err == nil && len(b) >= 16 {
		return string(b)
	}
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	s := hex.EncodeToString(raw[:])
	_ = store.WriteFileAtomic(path, []byte(s), 0o600)
	return s
}

func (a *App) LastError() string {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	return a.lastError
}

func (a *App) buildConfig(profile []byte) ([]byte, error) {
	s := a.Settings.Get()
	return runcfg.Build(profile, runcfg.Inputs{
		Settings:          s,
		Po0ReportURLs:     a.po0ReportURLs(),
		APIListen:         apiListen,
		APISecret:         a.Core.Secret,
		UIPath:            a.UIPath,
		ExtraFakeIPFilter: a.Mesh.Hosts(),
		// Docker 版没有透明代理：TUN 一律关（runcfg 在 TUN 为 nil 时写 enable: false）
		MeshDirect: a.Mesh.DirectOn(),
	})
}

// panelHosts：登录的主控（panel.json 的 base / sub_base；没登录是零值）
func (a *App) panelHosts() store.PanelHosts {
	var h store.PanelHosts
	if data, err := os.ReadFile(filepath.Join(a.Core.Paths.Panel, "panel.json")); err == nil {
		_ = json.Unmarshal(data, &h)
	}
	return h
}

// MeshDirectChanged：开 / 关喵窝、退出喵窝、拨「白名单节点经喵窝连线」之后调，before = 改之前 DirectOn() 的值。
// 生效与否变了：在用的是登录主控的订阅就重拉（带新的 X-MeowX-Mesh，主控据此给不给喵窝版节点），内核开着就按新状态重新生成
// 运行配置（重拉失败也重新生成：关着时摘掉喵窝版节点）
func (a *App) MeshDirectChanged(ctx context.Context, before bool) {
	after := a.Mesh.DirectOn()
	if after == before {
		return
	}
	state := "不生效"
	if after {
		state = "生效"
	}
	a.Log.Add("mesh", "白名单节点经喵窝连线："+state)
	s := a.Settings.Get()
	if p, ok := a.Profiles.Get(s.Profile); ok && store.IsPanelSubscription(p, a.panelHosts()) {
		if _, err := a.Profiles.Update(ctx, p.ID); err != nil {
			a.Log.Add("agent", fmt.Sprintf("重拉订阅「%s」失败：%v", p.Name, err))
		} else {
			a.Log.Add("agent", fmt.Sprintf("重拉订阅「%s」", p.Name))
		}
	}
	if s.Enabled {
		_ = a.Apply(ctx)
	}
}

// Po0ReportURLs：po0 实际上报的地址（同 po0ReportURLs），控制接口改了主控登记的一台后据此判断要不要重载
func (a *App) Po0ReportURLs() []string { return a.po0ReportURLs() }

// po0 实际上报的地址（开着 po0 加白时）：每台 po0 直连
func (a *App) po0ReportURLs() []string {
	data, err := os.ReadFile(filepath.Join(a.Core.Paths.Panel, "po0.json"))
	if err != nil {
		return nil
	}
	var st struct {
		Enabled    bool     `json:"enabled"`
		ReportURLs []string `json:"report_urls"`
	}
	if json.Unmarshal(data, &st) != nil || !st.Enabled {
		return nil
	}
	return st.ReportURLs
}

// Apply 按当前设置起停内核：关着就停；开着就生成运行配置（失败时运行中的不动）再重启内核
func (a *App) Apply(ctx context.Context) error {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	err := a.applyLocked(ctx)
	if err != nil {
		a.lastError = err.Error()
		a.Log.Add("agent", "应用设置失败："+err.Error())
	} else {
		a.lastError = ""
	}
	return err
}

func (a *App) applyLocked(ctx context.Context) error {
	s := a.Settings.Get()
	if !s.Enabled {
		a.Core.Stop()
		return nil
	}
	if s.Profile == "" {
		return errors.New("还没有选订阅")
	}
	if _, ok := a.Profiles.Get(s.Profile); !ok {
		return errors.New("选的订阅不存在了")
	}
	profile, err := os.ReadFile(a.Profiles.Path(s.Profile))
	if err != nil {
		return fmt.Errorf("读订阅内容：%w", err)
	}
	cfg, err := a.buildConfig(profile)
	if err != nil {
		return err
	}
	if s.TestProfile {
		if err := a.Core.Test(ctx, cfg); err != nil {
			return fmt.Errorf("新配置没通过内核检查，运行中的保持不变：%w", err)
		}
	}
	if err := store.WriteFileAtomic(a.Core.Paths.ConfigPath(), cfg, 0o600); err != nil {
		return err
	}
	a.Log.Add("agent", "启动内核")
	if err := a.Core.Start(ctx); err != nil {
		return err
	}
	// 主控实时通道：内核每次起来都要重新交给它（内核里只有落盘的覆盖表与订阅 rev，通道配置不落盘）
	a.KickRealtime()
	return nil
}

// Shutdown：容器停止时（停内核；喵窝收掉 tailscaled 与防火墙）
func (a *App) Shutdown() {
	a.Core.Stop()
	a.Mesh.Shutdown()
}

// Loop：定时任务（订阅自动更新、白名单上报、喵窝的设备中继 / 路径上报），每分钟看一次
func (a *App) Loop(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	var lastReport time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			a.autoUpdate(ctx, now)
			if a.reportDue(now, lastReport) {
				lastReport = now
				a.panelReport(ctx, true)
			}
			// 喵窝开着：报路径、报中继、按主控的 desired 开关中继与防火墙（内核 panel mesh tick，规格 mesh-peer-relay.md §5.3）
			if a.Settings.Get().Mesh.Enabled {
				go a.Mesh.Tick(ctx, false)
			}
		}
	}
}

func (a *App) autoUpdate(ctx context.Context, now time.Time) {
	s := a.Settings.Get()
	for _, id := range a.Profiles.Due(s.AutoUpdateHours, now) {
		p, err := a.Profiles.Update(ctx, id)
		if err != nil {
			a.Log.Add("agent", fmt.Sprintf("自动更新订阅「%s」失败：%v", p.Name, err))
			continue
		}
		a.Log.Add("agent", fmt.Sprintf("自动更新订阅「%s」", p.Name))
		if s.Enabled && s.Profile == id {
			_ = a.Apply(ctx)
		}
	}
}

// 白名单上报间隔同客户端：有 po0、GGY 或 AkileCDN 加白时每 10 分钟，只有主控账户时每小时；内核没在跑不报
func (a *App) reportDue(now, last time.Time) bool {
	if !a.Core.Status().Running {
		return false
	}
	interval := time.Hour
	if len(a.po0ReportURLs()) > 0 || a.ggyActive() || a.akileActive() {
		interval = 10 * time.Minute
	} else if _, err := os.Stat(filepath.Join(a.Core.Paths.Panel, "panel.json")); err != nil {
		return false
	}
	return now.Sub(last) >= interval
}

// GGY 加白开着且至少一个 token（与主控账户无关，没登录也报）
func (a *App) ggyActive() bool {
	data, err := os.ReadFile(filepath.Join(a.Core.Paths.Panel, "ggy.json"))
	if err != nil {
		return false
	}
	var st struct {
		Enabled bool     `json:"enabled"`
		Tokens  []string `json:"tokens"`
	}
	return json.Unmarshal(data, &st) == nil && st.Enabled && len(st.Tokens) > 0
}

// AkileCDN 白名单开着、有 API Key、至少一个节点（与主控账户无关，没登录也报）
func (a *App) akileActive() bool {
	data, err := os.ReadFile(a.Core.Paths.AkileStatePath())
	if err != nil {
		return false
	}
	var st struct {
		Enabled bool              `json:"enabled"`
		Key     string            `json:"key"`
		Nodes   []json.RawMessage `json:"nodes"`
	}
	return json.Unmarshal(data, &st) == nil && st.Enabled && st.Key != "" && len(st.Nodes) > 0
}

// AkileNodesConfig：「从订阅添加节点」读哪份配置——内核在跑就是运行配置（实际在用的），没在跑就是选中的订阅（下次启动用的）
func (a *App) AkileNodesConfig() string {
	run := a.Core.Paths.ConfigPath()
	if a.Core.Status().Running {
		if _, err := os.Stat(run); err == nil {
			return run
		}
	}
	if id := a.Settings.Get().Profile; id != "" {
		if _, ok := a.Profiles.Get(id); ok {
			return a.Profiles.Path(id)
		}
	}
	return run
}

// ReportSoon：打开 po0 加白 / 添加自定义 po0 之后在后台补报一次白名单（同 OpenWrt 版），界面过一会儿就能看到每台的结果；
// 同定时上报，内核没在跑不报
func (a *App) ReportSoon() {
	if !a.Core.Status().Running {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := a.Core.Panel(ctx, "report"); err != nil {
			a.Log.Add("agent", "白名单上报失败："+err.Error())
		}
	}()
}

// timer = 定时那一轮：AkileCDN 只在出口 IP 变了时才写（一条规则只放一个 IP，多台设备都开时别每 10 分钟互相覆盖）
func (a *App) panelReport(ctx context.Context, timer bool) {
	before := fmt.Sprint(a.po0ReportURLs())
	if _, err := a.Core.Panel(ctx, "report"); err != nil {
		a.Log.Add("agent", "白名单上报失败："+err.Error())
	}
	if a.akileActive() {
		args := []string{"akile", "report"}
		if timer {
			args = append(args, "--timer")
		}
		if _, err := a.Core.Panel(ctx, args...); err != nil {
			a.Log.Add("agent", "AkileCDN 白名单上报失败："+err.Error())
		}
	}
	// 主控下发的 po0 列表变了：重载让直连规则跟上
	if fmt.Sprint(a.po0ReportURLs()) != before {
		a.Log.Add("agent", "po0 列表变了，重载")
		_ = a.Apply(ctx)
	}
}
