package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

var (
	rootCmd = &cobra.Command{
		Use:           "derper",
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runServer()
		},
	}
	logLevel   string
	configFile string
)

func init() {
	cobra.OnInitialize(initLog)
	cobra.OnInitialize(initConfig)

	rootCmd.PersistentFlags().StringVar(&logLevel, "log-level", "info", "log level")
	rootCmd.PersistentFlags().StringVar(&configFile, "config", defaultConfigFile(), "config file path")
}

func initConfig() {
	viper.AutomaticEnv()
	viper.SetEnvPrefix("derper")
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) && !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "failed to read config file %q: %v\n", configFile, err)
		}
	}
}

func initLog() {
	var config zap.Config
	if Version == "dev" {
		config = zap.NewDevelopmentConfig()
	} else {
		config = zap.NewProductionConfig()
	}
	err := config.Level.UnmarshalText([]byte(logLevel))
	if err != nil {
		fmt.Printf("failed to parse log level: %s\n", logLevel)
	}
	logger, err := config.Build()
	if err != nil {
		panic(err)
	}
	zap.ReplaceGlobals(logger)
}

// Execute executes the root command.
func Execute() error {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "derper failed: %v\n", err)
		maybePauseOnWindowsError()
		return err
	}
	return nil
}

func defaultConfigFile() string {
	return "./derper.yaml"
}

func defaultDataPath() string {
	return "./data"
}
