package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	Database  DatabaseConfig  `mapstructure:"database"`
	Migration MigrationConfig `mapstructure:"migration"`
	Masking   MaskingConfig   `mapstructure:"masking"`
	Scheduler SchedulerConfig `mapstructure:"scheduler"`
	API       APIConfig       `mapstructure:"api"`
	Logging   LoggingConfig   `mapstructure:"logging"`
}

type DatabaseConfig struct {
	Production DatabaseConnectionConfig `mapstructure:"production"`
	Staging    DatabaseConnectionConfig `mapstructure:"staging"`
}

type DatabaseConnectionConfig struct {
	Host           string `mapstructure:"host"`
	Port           int    `mapstructure:"port"`
	Database       string `mapstructure:"database"`
	User           string `mapstructure:"user"`
	Password       string `mapstructure:"password"`
	MaxConnections int    `mapstructure:"max_connections"`
	SSLMode        string `mapstructure:"ssl_mode"`
}

type MigrationConfig struct {
	BatchSize     int      `mapstructure:"batch_size"`
	Concurrency   int      `mapstructure:"concurrency"`
	Mode          string   `mapstructure:"mode"`
	StopOnError   bool     `mapstructure:"stop_on_error"`
	ExcludeTables []string `mapstructure:"exclude_tables"`
}

type MaskingConfig struct {
	Rules         []MaskingRule `mapstructure:"rules"`
	Deterministic bool          `mapstructure:"deterministic"`
	Seed          string        `mapstructure:"seed"`
}

type MaskingRule struct {
	Pattern string `mapstructure:"pattern"`
	Table   string `mapstructure:"table"`
	Column  string `mapstructure:"column"`
	Method  string `mapstructure:"method"`
}

type SchedulerConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Cron    string `mapstructure:"cron"`
	Mode    string `mapstructure:"mode"`
}

type APIConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Port    int    `mapstructure:"port"`
	AuthKey string `mapstructure:"auth_key"`
}

type LoggingConfig struct {
	Level    string   `mapstructure:"level"`
	Output   []string `mapstructure:"output"`
	FilePath string   `mapstructure:"file_path"`
}

func Load(configPath string) (*Config, error) {
	v := viper.New()

	if configPath != "" {
		v.SetConfigFile(configPath)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath("./config")
		v.AddConfigPath(".")
	}

	v.AutomaticEnv()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	var config Config
	if err := v.Unmarshal(&config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	expandEnvVars(&config)

	if err := validate(&config); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return &config, nil
}

func expandEnvVars(config *Config) {
	config.Database.Production.Password = os.ExpandEnv(config.Database.Production.Password)
	config.Database.Staging.Password = os.ExpandEnv(config.Database.Staging.Password)
	config.API.AuthKey = os.ExpandEnv(config.API.AuthKey)
}

func validate(config *Config) error {
	if config.Database.Production.Host == "" {
		return fmt.Errorf("production database host is required")
	}
	if config.Database.Staging.Host == "" {
		return fmt.Errorf("staging database host is required")
	}
	if config.Migration.BatchSize <= 0 {
		return fmt.Errorf("batch size must be greater than 0")
	}
	if config.Migration.Mode != "full" && config.Migration.Mode != "incremental" {
		return fmt.Errorf("mode must be 'full' or 'incremental'")
	}
	return nil
}

func (c *DatabaseConnectionConfig) ConnectionString() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.Host, c.Port, c.User, c.Password, c.Database, c.SSLMode,
	)
}
