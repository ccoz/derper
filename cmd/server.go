package cmd

import (
	"fmt"
	"os"
	"reflect"
	"strconv"
	"time"

	"github.com/ccoz/derper/derper"
	"github.com/mitchellh/mapstructure"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

var (
	derperConfig = defaultDerperConfig()
)

var serverCmd = &cobra.Command{
	Use: "server",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runServer()
	},
}

func init() {
	cobra.OnInitialize(initDerperConfig)

	rootCmd.AddCommand(serverCmd)
	bindServerFlags(rootCmd.PersistentFlags())

	viper.BindPFlags(rootCmd.PersistentFlags())
}

func bindServerFlags(flags *pflag.FlagSet) {
	flags.Duration("config.FetchInterval", 24*time.Hour, "fetch interval")
	flags.Duration("config.UpdateInterval", 4*time.Hour, "tailscale update interval")
	flags.Duration("config.DeleteInterval", 24*time.Hour, "refresh interval")
	flags.String("config.Address", ":8080", "address")
	flags.Duration("config.DERPMapPolicy.RecheckInterval", time.Hour, "recheck interval")
	flags.Duration("config.DERPMapPolicy.CheckDuration", 5*time.Second, "check duration")
	flags.Float64("config.DERPMapPolicy.BaselineBandwidth", 2, "bandwidth limit, unit: Mbps")
	flags.Int("config.DERPMapPolicy.TestConcurrency", 4, "test concurrency")
	flags.String("config.AdminToken", "", "admin token")
	flags.String("config.DataPath", defaultDataPath(), "data path")
	flags.String("config.Account", "", "tailscale tailnet account")
	flags.String("config.ApiKey", "", "tailscale api key")
}

func defaultDerperConfig() derper.DerperConfig {
	return derper.DerperConfig{
		Address:        ":8080",
		DataPath:       defaultDataPath(),
		FetchInterval:  24 * time.Hour,
		UpdateInterval: 4 * time.Hour,
		DeleteInterval: 24 * time.Hour,
		DERPMapPolicy: derper.DERPMapPolicy{
			RecheckInterval:   time.Hour,
			CheckDuration:     5 * time.Second,
			TestConcurrency:   4,
			BaselineBandwidth: 2,
		},
	}
}

func runServer() error {
	server, err := derper.NewDerper(derperConfig)
	if err != nil {
		return fmt.Errorf("create derper: %w", err)
	}

	zap.L().Info("starting derper",
		zap.Int("pid", os.Getpid()),
		zap.String("address", derperConfig.Address),
		zap.String("dataPath", derperConfig.DataPath),
	)

	if err := server.Start(); err != nil {
		return fmt.Errorf("start derper: %w", err)
	}

	return nil
}

func toTimeHookFunc() mapstructure.DecodeHookFunc {
	return func(
		f reflect.Type,
		t reflect.Type,
		data interface{}) (interface{}, error) {
		if t == reflect.TypeOf(float64(0)) {
			switch f.Kind() {
			case reflect.String:
				return strconv.ParseFloat(data.(string), 64)
			case reflect.Int64:
				return float64(data.(int64)), nil
			default:
				return data, nil
			}
		} else if t == reflect.TypeOf(time.Time{}) {
			switch f.Kind() {
			case reflect.String:
				return time.Parse(time.RFC3339, data.(string))
			case reflect.Float64:
				return time.Unix(0, int64(data.(float64))*int64(time.Millisecond)), nil
			case reflect.Int64:
				return time.Unix(0, data.(int64)*int64(time.Millisecond)), nil
			default:
				return data, nil
			}
		} else if t == reflect.TypeOf(time.Duration(0)) {
			switch f.Kind() {
			case reflect.String:
				return time.ParseDuration(data.(string))
			case reflect.Float64:
				return time.Duration(data.(float64)), nil
			case reflect.Int64:
				return time.Duration(data.(int64)), nil
			default:
				return data, nil
			}
		}

		return data, nil
	}
}

func decode(input interface{}, result interface{}) error {
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Metadata: nil,
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			toTimeHookFunc()),
		Result: result,
	})
	if err != nil {
		return err
	}

	if err := decoder.Decode(input); err != nil {
		return err
	}
	return err
}

func initDerperConfig() {
	derperConfig = defaultDerperConfig()

	input := viper.AllSettings()["config"]
	if input == nil {
		return
	}

	err := decode(input, &derperConfig)
	if err != nil {
		zap.L().Fatal("failed to decode config", zap.Error(err))
	}
}
