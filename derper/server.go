package derper

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/ccoz/derper/docs"
	"github.com/ccoz/derper/persistent"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/basicauth"
	"github.com/gofiber/fiber/v2/middleware/monitor"
	"github.com/gofiber/fiber/v2/middleware/pprof"
	"github.com/gofiber/swagger"
	"go.uber.org/zap"
)

type Derper struct {
	config     DerperConfig
	app        *fiber.App
	derpMap    *Map
	persistent *persistent.Persistent
}

type DerperConfig struct {
	Address        string        `json:"address"`
	AdminToken     string        `json:"adminToken"`
	FetchInterval  time.Duration `json:"fetchInterval"`
	DERPMapPolicy  DERPMapPolicy `json:"derpMapPolicy"`
	DataPath       string        `json:"dataPath"`
	Account        string        `json:"account"`
	ApiKey         string        `json:"apiKey"`
	UpdateInterval time.Duration `json:"updateInterval"`
	DeleteInterval time.Duration `json:"deleteInterval"`
}

type DERPCandidate struct {
	IP             string `json:"ip"`
	Port           string `json:"port"`
	Host           string `json:"host"`
	Protocol       string `json:"protocol"`
	Country        string `json:"country"`
	Region         string `json:"region"`
	City           string `json:"city"`
	ASOrganization string `json:"as_organization"`
}

// LocalDataRecord represents one line in DataPath/result.json.
type LocalDataRecord struct {
	BaseProtocol   string `json:"base_protocol"`
	ASOrganization string `json:"as_organization"`
	City           string `json:"city"`
	Country        string `json:"country"`
	Host           string `json:"host"`
	IP             string `json:"ip"`
	Port           string `json:"port"`
	Region         string `json:"region"`
}

func NewDerper(config DerperConfig) (*Derper, error) {
	app := fiber.New()

	p, err := persistent.NewPersistent(config.DataPath)
	if err != nil {
		return nil, err
	}

	derper := &Derper{
		config:     config,
		app:        app,
		derpMap:    NewMap(&config.DERPMapPolicy),
		persistent: p,
	}

	if err := derper.persistent.Load("derp_map", derper.derpMap); err != nil {
		if os.IsNotExist(err) {
			zap.L().Info("derp_map cache not found, rebuilding from result.json")
		} else {
			zap.L().Warn("failed to load derp_map from persistent storage, will rebuild from result.json", zap.Error(err))
		}
		derper.LoadSourceData()
	}

	app.Get("/swagger/*", swagger.HandlerDefault)

	app.Get("/", derper.index)
	app.Get("/derp.json", derper.getDerp)
	app.Get("/derp_sort.json", derper.sortDerp)
	app.Get("/update", derper.updateTailscale)

	if config.AdminToken != "" {
		adminAPI := app.Group("/admin", basicauth.New(basicauth.Config{
			Users: map[string]string{
				"admin": config.AdminToken,
			},
		}))

		adminAPI.Get("/", derper.adminIndex)
		adminAPI.Get("/monitor", monitor.New())
		adminAPI.Use(pprof.New(pprof.Config{
			Prefix: "/admin",
		}))
		adminAPI.Get("/config", derper.getConfig)
		adminAPI.Post("/config", derper.setConfig)
	}

	return derper, nil
}

// ToDERPCandidate normalizes a raw result.json line into a candidate node.
func (r *LocalDataRecord) ToDERPCandidate() DERPCandidate {
	protocol := strings.ToLower(strings.TrimSpace(r.BaseProtocol))
	if protocol == "" {
		protocol = "http"
	}
	if strings.HasPrefix(r.Host, "https://") {
		protocol = "https"
	} else if strings.HasPrefix(r.Host, "http://") {
		protocol = "http"
	}

	host := r.Host
	if !strings.Contains(host, "://") {
		host = protocol + "://" + host
	}

	return DERPCandidate{
		IP:             r.IP,
		Port:           r.Port,
		Host:           host,
		Protocol:       protocol,
		Country:        r.Country,
		Region:         r.Region,
		City:           r.City,
		ASOrganization: r.ASOrganization,
	}
}

func (d *Derper) LoadDataFromFile() error {
	logger := zap.L()
	filePath := filepath.Join(d.config.DataPath, "result.json")
	logger.Info("loading data from file", zap.String("path", filePath))

	file, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("failed to open data file: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	count := 0
	for scanner.Scan() {
		var record LocalDataRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			logger.Error("failed to parse json line", zap.Error(err), zap.String("line", scanner.Text()))
			continue
		}

		candidate := record.ToDERPCandidate()
		if err := d.derpMap.AddCandidate(candidate); err != nil {
			logger.Debug("failed to add result", zap.Error(err), zap.String("host", record.Host))
			continue
		}
		count++

		// Persist progress periodically when importing large files.
		if count%10 == 0 {
			if err := d.persistent.Save("derp_map", d.derpMap); err != nil {
				logger.Error("failed to save derp_map", zap.Error(err))
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error reading file: %w", err)
	}

	if err := d.persistent.Save("derp_map", d.derpMap); err != nil {
		logger.Error("failed to save derp_map", zap.Error(err))
	}

	logger.Info("finished loading data from file", zap.Int("count", count))
	return nil
}

func (d *Derper) ResetSourceData() {
	logger := zap.L()
	logger.Info("resetting cached derp map")
	if err := d.persistent.Delete("derp_map"); err != nil {
		logger.Error("failed to delete derp_map", zap.Error(err))
	}
	d.derpMap = NewMap(&d.config.DERPMapPolicy)
	d.LoadSourceData()
}

func (d *Derper) LoadSourceData() {
	logger := zap.L()
	logger.Info("loading data from local file")
	if err := d.LoadDataFromFile(); err != nil {
		logger.Error("failed to load data from file", zap.Error(err))
	}
}

func (d *Derper) Start() error {
	go d.derpMap.Recheck()

	go func() {
		for {
			time.Sleep(d.nextRunDelay("last_fetch", d.config.FetchInterval))
			d.LoadSourceData()

			if err := d.persistent.Save("last_fetch", time.Now()); err != nil {
				zap.L().Error("failed to save last_fetch", zap.Error(err))
			}
		}
	}()

	if d.hasTailscaleConfig() {
		go func() {
			for {
				time.Sleep(d.nextRunDelay("last_fetch_tailscale", d.config.UpdateInterval))
				d.autoupdateTailscale()

				if err := d.persistent.Save("last_fetch_tailscale", time.Now()); err != nil {
					zap.L().Error("failed to save last_fetch_tailscale", zap.Error(err))
				}
			}
		}()
	} else {
		zap.L().Info("tailscale auto update disabled", zap.String("reason", "account or api key not configured"))
	}

	go func() {
		for {
			time.Sleep(d.nextRunDelay("last_delete", d.config.DeleteInterval))
			d.ResetSourceData()

			if err := d.persistent.Save("last_delete", time.Now()); err != nil {
				zap.L().Error("failed to save last_delete", zap.Error(err))
			}
		}
	}()

	if err := d.app.Listen(d.config.Address); err != nil {
		return fmt.Errorf("listen on %s: %w", d.config.Address, err)
	}
	return nil
}

func (d *Derper) nextRunDelay(filename string, interval time.Duration) time.Duration {
	if interval <= 0 {
		return 0
	}

	var lastRun time.Time
	err := d.persistent.Load(filename, &lastRun)
	switch {
	case err == nil && !lastRun.IsZero():
		elapsed := time.Since(lastRun)
		if elapsed < 0 {
			return interval
		}
		if elapsed >= interval {
			return 0
		}
		return interval - elapsed
	case err == nil || os.IsNotExist(err):
		if saveErr := d.persistent.Save(filename, time.Now()); saveErr != nil {
			zap.L().Warn("failed to initialize scheduler state", zap.String("filename", filename), zap.Error(saveErr))
		}
		return interval
	default:
		zap.L().Warn("failed to load scheduler state, using current time", zap.String("filename", filename), zap.Error(err))
		return interval
	}
}

func (d *Derper) hasTailscaleConfig() bool {
	return strings.TrimSpace(d.config.Account) != "" && strings.TrimSpace(d.config.ApiKey) != ""
}

// @Summary Index
// @Produce html
// @Router / [get]
func (d *Derper) index(c *fiber.Ctx) error {
	c.Set("Content-Type", "text/html")
	page, err := d.renderDashboard()
	if err != nil {
		return err
	}
	return c.SendString(page)
}

// @Summary Get DERP Map
// @Param all query boolean false "return all regions without filtering"
// @Param status query string false "alive|error|unknown" Enums(alive, error, unknown)
// @Param latency-limit query string false "latency limit, e.g. 500ms"
// @Param bandwidth-limit query string false "bandwidth limit, e.g. 2Mbps"
// @Produce json
// @Success 200 {object} derper.DERPMap
// @Router /derp.json [get]
func (d *Derper) getDerp(c *fiber.Ctx) error {
	var filter DERPMapFilter
	if err := c.QueryParser(&filter); err != nil {
		return err
	}
	m, err := d.derpMap.FilterDERPMap(filter)
	if err != nil {
		return err
	}
	return c.JSON(m)
}

// @Summary Get Top DERP Regions
// @Produce json
// @Success 200 {object} derper.DERPResult
// @Router /derp_sort.json [get]
func (d *Derper) sortDerp(c *fiber.Ctx) error {
	m, err := d.derpMap.SortTopKDERPMap(20)
	if err != nil {
		return err
	}
	return c.JSON(m)
}

// @Summary Update Tailscale ACL
// @Produce json
// @Success 200 {string} string
// @Router /update [get]
func (d *Derper) updateTailscale(c *fiber.Ctx) error {
	if !d.hasTailscaleConfig() {
		return fiber.NewError(fiber.StatusBadRequest, "tailscale account or api key is not configured")
	}

	m, err := d.derpMap.SortTopKDERPMap(20)
	if err != nil {
		return err
	}
	t, err := UpdateACL(m.Regions, d.config.Account, d.config.ApiKey)
	if err != nil {
		return fiber.NewError(fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(t)
}

func (d *Derper) autoupdateTailscale() {
	if !d.hasTailscaleConfig() {
		return
	}

	m, err := d.derpMap.SortTopKDERPMap(20)
	if err != nil {
		zap.L().Warn("failed to sort DERP regions before tailscale update", zap.Error(err))
		return
	}
	if _, err := UpdateACL(m.Regions, d.config.Account, d.config.ApiKey); err != nil {
		zap.L().Warn("failed to update tailscale ACL", zap.Error(err))
	}
}

// @securityDefinitions.basic BasicAuth

// @Summary Admin Index
// @Produce html
// @Security BasicAuth
// @Router /admin [get]
func (d *Derper) adminIndex(c *fiber.Ctx) error {
	c.Set("Content-Type", "text/html")
	return c.SendString(`
	<a href="/admin/monitor">monitor</a><br/>
	<a href="/admin/debug/pprof">pprof</a><br/>
	<a href="/admin/config">config</a> or <code>POST</code> to change config <br/>
	`)
}

// @Summary Get Server Config
// @Produce json
// @Security BasicAuth
// @Success 200 {object} derper.DerperConfig
// @Router /admin/config [get]
func (d *Derper) getConfig(c *fiber.Ctx) error {
	return c.JSON(d.config)
}

// @Summary Change Server Config
// @Accept json
// @Param config body derper.DerperConfig true "config"
// @Produce json
// @Security BasicAuth
// @Success 200 {object} derper.DerperConfig
// @Router /admin/config [post]
func (d *Derper) setConfig(c *fiber.Ctx) error {
	if err := c.BodyParser(&d.config); err != nil {
		return err
	}
	return c.JSON(d.config)
}
