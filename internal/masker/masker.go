package masker

import (
	"fmt"
	"strings"

	"kantok-migration-worker/internal/config"
	"kantok-migration-worker/internal/logger"

	"github.com/jaswdr/faker"
)

type DataMasker struct {
	faker  faker.Faker
	rules  map[string]map[string]string
}

func NewDataMasker(cfg config.MaskingConfig) *DataMasker {
	fake := faker.New()

	rules := make(map[string]map[string]string)
	for _, rule := range cfg.Rules {
		if rule.Pattern != "" {
			if rules["_patterns"] == nil {
				rules["_patterns"] = make(map[string]string)
			}
			rules["_patterns"][rule.Pattern] = rule.Method
		} else if rule.Table != "" && rule.Column != "" {
			if rules[rule.Table] == nil {
				rules[rule.Table] = make(map[string]string)
			}
			rules[rule.Table][rule.Column] = rule.Method
		}
	}

	logger.Log.Infow("Data masker initialized",
		"deterministic", cfg.Deterministic,
		"rules_count", len(cfg.Rules),
	)

	return &DataMasker{
		faker: fake,
		rules: rules,
	}
}

func (dm *DataMasker) MaskRow(tableName string, row map[string]interface{}) map[string]interface{} {
	maskedRow := make(map[string]interface{})
	
	for column, value := range row {
		if value == nil {
			maskedRow[column] = nil
			continue
		}

		method := dm.getMaskingMethod(tableName, column)
		if method != "" {
			maskedRow[column] = dm.applyMasking(method, value)
		} else {
			maskedRow[column] = value
		}
	}
	
	return maskedRow
}

func (dm *DataMasker) MaskBatch(tableName string, rows []map[string]interface{}) []map[string]interface{} {
	masked := make([]map[string]interface{}, len(rows))
	for i, row := range rows {
		masked[i] = dm.MaskRow(tableName, row)
	}
	return masked
}

func (dm *DataMasker) getMaskingMethod(tableName, columnName string) string {
	if tableRules, ok := dm.rules[tableName]; ok {
		if method, ok := tableRules[columnName]; ok {
			return method
		}
	}

	if patterns, ok := dm.rules["_patterns"]; ok {
		for pattern, method := range patterns {
			if matchPattern(columnName, pattern) {
				return method
			}
		}
	}

	return ""
}

func (dm *DataMasker) applyMasking(method string, value interface{}) interface{} {
	switch strings.ToLower(method) {
	case "name":
		return dm.faker.Person().Name()
	case "email":
		return dm.faker.Internet().Email()
	case "phone":
		return dm.faker.Phone().Number()
	case "company":
		return dm.faker.Company().Name()
	case "uuid":
		return dm.faker.UUID().V4()
	case "address":
		return dm.faker.Address().Address()
	case "city":
		return dm.faker.Address().City()
	case "country":
		return dm.faker.Address().Country()
	case "url":
		return dm.faker.Internet().URL()
	case "username":
		return dm.faker.Internet().User()
	case "password":
		return dm.faker.Internet().Password()
	case "jobttitle":
		return dm.faker.Person().TitleMale()
	case "text":
		return dm.faker.Lorem().Sentence(10)
	default:
		logger.Log.Warnw("Unknown masking method, using original value",
			"method", method,
			"value_type", fmt.Sprintf("%T", value),
		)
		return value
	}
}

func matchPattern(columnName, pattern string) bool {
	if strings.HasPrefix(pattern, "*") && strings.HasSuffix(pattern, "*") {
		substr := strings.Trim(pattern, "*")
		return strings.Contains(columnName, substr)
	} else if strings.HasPrefix(pattern, "*") {
		suffix := strings.TrimPrefix(pattern, "*")
		return strings.HasSuffix(columnName, suffix)
	} else if strings.HasSuffix(pattern, "*") {
		prefix := strings.TrimSuffix(pattern, "*")
		return strings.HasPrefix(columnName, prefix)
	}
	return columnName == pattern
}

func (dm *DataMasker) ShouldMask(tableName, columnName string) bool {
	return dm.getMaskingMethod(tableName, columnName) != ""
}
