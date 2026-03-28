package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// GetCurrentTimeTool 获取当前时间工具
type GetCurrentTimeTool struct {
	tools *Tools
}

func (gct *GetCurrentTimeTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "get_current_time",
		Desc: "获取当前日期和时间信息。使用场景：当用户询问现在是几点、今天日期、当前时间等问题时。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"city": {
				Type:     schema.String,
				Desc:     "城市名称（可选），用于获取特定城市的时间，如：北京、上海、东京、纽约等",
				Required: false,
			},
			"date": {
				Type:     schema.String,
				Desc:     "日期（可选），用于获取特定日期的信息，如：今天、明天、2024-01-01",
				Required: false,
			},
		}),
	}, nil
}

func (gct *GetCurrentTimeTool) Invoke(ctx context.Context, params []byte, opts ...tool.Option) (result []byte, err error) {
	var args struct {
		City string `json:"city,omitempty"`
		Date string `json:"date,omitempty"`
	}
	if err := json.Unmarshal(params, &args); err != nil {
		return nil, fmt.Errorf("failed to unmarshal params: %w", err)
	}

	resultStr, err := gct.tools.GetCurrentTimeTool(ctx, args.City, args.Date)
	if err != nil {
		return nil, err
	}

	return json.Marshal(resultStr)
}

func (gct *GetCurrentTimeTool) Meta() ToolMeta {
	return ToolMeta{
		Priority: 1,
		Rule:     `问题涉及时间/日期（"现在几点""今天几号""星期几"） → 调用 get_current_time`,
	}
}

func (gct *GetCurrentTimeTool) Summarize(result string, success bool) string {
	if !success {
		return "执行失败"
	}
	if idx := strings.Index(result, "当前时间："); idx >= 0 {
		end := strings.Index(result[idx:], "\n")
		if end > 0 {
			return result[idx : idx+end]
		}
		return result[idx:]
	}
	return "时间查询完成"
}

// GetCurrentTimeTool 获取当前时间
func (t *Tools) GetCurrentTimeTool(ctx context.Context, city, date string) (string, error) {
	now := time.Now()
	location, err := time.LoadLocation("Asia/Shanghai")
	if err == nil {
		now = now.In(location)
	}

	dateStr := now.Format("2006年01月02日")
	timeStr := now.Format("15:04:05")
	weekdayStr := getWeekdayCN(now.Weekday())

	result := fmt.Sprintf("当前时间：%s %s（%s）", dateStr, timeStr, weekdayStr)

	if city != "" {
		result += fmt.Sprintf("\n城市：%s", city)
	}

	return result, nil
}

// getWeekdayCN 获取中文星期
func getWeekdayCN(weekday time.Weekday) string {
	weekdays := []string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	return weekdays[weekday]
}
