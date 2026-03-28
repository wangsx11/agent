package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// GetWeatherTool 获取天气信息工具
type GetWeatherTool struct {
	tools *Tools
}

func (gw *GetWeatherTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "get_weather",
		Desc: "获取指定城市的天气信息。使用场景：当用户询问某地的天气情况时。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"city": {
				Type:     schema.String,
				Desc:     "城市名称，用于查询该城市的天气，如：北京、上海、广州、深圳",
				Required: true,
			},
		}),
	}, nil
}

func (gw *GetWeatherTool) Invoke(ctx context.Context, params []byte, opts ...tool.Option) (result []byte, err error) {
	var args struct {
		City string `json:"city"`
	}
	if err := json.Unmarshal(params, &args); err != nil {
		return nil, fmt.Errorf("failed to unmarshal params: %w", err)
	}

	resultStr, err := gw.tools.GetWeatherTool(ctx, args.City)
	if err != nil {
		return nil, err
	}

	return json.Marshal(resultStr)
}

func (gw *GetWeatherTool) Meta() ToolMeta {
	return ToolMeta{
		Priority: 2,
		Rule:     `问题涉及天气（"天气怎么样""会下雨吗""温度多少"） → 调用 get_weather（城市名从问题中提取，缺失则询问用户）`,
	}
}

func (gw *GetWeatherTool) Summarize(result string, success bool) string {
	if !success {
		return "执行失败"
	}
	if idx := strings.Index(result, "温度："); idx >= 0 {
		end := strings.Index(result[idx:], "\n")
		if end > 0 {
			return result[idx : idx+end]
		}
		if len(result)-idx < 30 {
			return result[idx:]
		}
		return result[idx : idx+20]
	}
	return "天气查询完成"
}

// GetWeatherTool 获取天气信息
func (t *Tools) GetWeatherTool(ctx context.Context, city string) (string, error) {
	if city == "" {
		city = "北京市"
	}
	// 若城市名不带行政级别后缀，自动补"市"，避免 geocoding API 查询失败
	if !strings.ContainsAny(city, "市区县省") {
		city += "市"
	}
	return t.openMeteoWeather(ctx, city)
}

// mockWeather 模拟天气数据
func (t *Tools) mockWeather(city string) string {
	return fmt.Sprintf(`[%s 天气信息]

温度：15°C ~ 22°C
天气：多云转晴
风向：东风 2-3级
空气湿度：65%%
温馨提示：今日天气适宜外出活动，早晚温差较大，请注意添加衣物。`, city)
}

// geocodingLookup 通过 Open-Meteo Geocoding API 查询城市坐标
func geocodingLookup(ctx context.Context, client *http.Client, city string) (name, country string, lat, lon float64, found bool, err error) {
	geoURL := fmt.Sprintf("https://geocoding-api.open-meteo.com/v1/search?name=%s&count=1&language=zh&format=json", url.QueryEscape(city))
	req, err := http.NewRequestWithContext(ctx, "GET", geoURL, nil)
	if err != nil {
		return "", "", 0, 0, false, fmt.Errorf("geocoding 请求创建失败: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", 0, 0, false, fmt.Errorf("geocoding 请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", 0, 0, false, fmt.Errorf("读取 geocoding 响应失败: %w", err)
	}
	var result struct {
		Results []struct {
			Name      string  `json:"name"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
			Country   string  `json:"country"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", "", 0, 0, false, fmt.Errorf("解析 geocoding 响应失败: %w", err)
	}
	if len(result.Results) == 0 {
		return "", "", 0, 0, false, nil
	}
	item := result.Results[0]
	return item.Name, item.Country, item.Latitude, item.Longitude, true, nil
}

// openMeteoWeather 使用 Open-Meteo API 获取天气（免费，无需 API Key）
func (t *Tools) openMeteoWeather(ctx context.Context, city string) (string, error) {
	client := &http.Client{Timeout: time.Duration(t.cfg.WeatherTimeoutSec) * time.Second}

	locName, country, lat, lon, found, err := geocodingLookup(ctx, client, city)
	if err != nil {
		return "", err
	}
	if !found {
		return fmt.Sprintf("未找到城市 [%s] 的地理位置信息，请尝试更完整的城市名称。", city), nil
	}

	weatherURL := fmt.Sprintf(
		"https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f&current=temperature_2m,relative_humidity_2m,wind_speed_10m,wind_direction_10m,weather_code&timezone=auto",
		lat, lon,
	)
	wReq, err := http.NewRequestWithContext(ctx, "GET", weatherURL, nil)
	if err != nil {
		return "", fmt.Errorf("天气请求创建失败: %w", err)
	}
	wResp, err := client.Do(wReq)
	if err != nil {
		return "", fmt.Errorf("天气请求失败: %w", err)
	}
	defer wResp.Body.Close()

	wBody, err := io.ReadAll(wResp.Body)
	if err != nil {
		return "", fmt.Errorf("读取天气响应失败: %w", err)
	}

	var weatherResult struct {
		Current struct {
			Temperature   float64 `json:"temperature_2m"`
			Humidity      int     `json:"relative_humidity_2m"`
			WindSpeed     float64 `json:"wind_speed_10m"`
			WindDirection int     `json:"wind_direction_10m"`
			WeatherCode   int     `json:"weather_code"`
		} `json:"current"`
	}
	if err := json.Unmarshal(wBody, &weatherResult); err != nil {
		return "", fmt.Errorf("解析天气响应失败: %w", err)
	}

	c := weatherResult.Current
	weatherDesc := wmoCodeToDesc(c.WeatherCode)
	windDir := degreesToDirection(c.WindDirection)

	return fmt.Sprintf(`[%s（%s）天气信息]

温度：%.1f°C
天气：%s
风向：%s 风速 %.1f km/h
相对湿度：%d%%
温馨提示：出行前请关注最新天气预报。`, locName, country, c.Temperature, weatherDesc, windDir, c.WindSpeed, c.Humidity), nil
}

// wmoCodeToDesc 将 WMO 天气代码转换为中文描述
func wmoCodeToDesc(code int) string {
	switch {
	case code == 0:
		return "晴天"
	case code == 1:
		return "基本晴朗"
	case code == 2:
		return "部分多云"
	case code == 3:
		return "阴天"
	case code >= 45 && code <= 48:
		return "有雾"
	case code >= 51 && code <= 55:
		return "毛毛雨"
	case code >= 61 && code <= 65:
		return "小雨到大雨"
	case code >= 71 && code <= 77:
		return "降雪"
	case code >= 80 && code <= 82:
		return "阵雨"
	case code >= 95 && code <= 99:
		return "雷暴"
	default:
		return "未知天气"
	}
}

// degreesToDirection 将风向角度转换为中文方位
func degreesToDirection(deg int) string {
	dirs := []string{"北", "东北", "东", "东南", "南", "西南", "西", "西北"}
	idx := int((float64(deg)+22.5)/45.0) % 8
	return dirs[idx]
}
