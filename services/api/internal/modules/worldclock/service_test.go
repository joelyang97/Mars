package worldclock

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/joelabx/mars/services/api/internal/errs"
)

func requireValidation(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("期望 400 validation_failed，实际没有报错")
	}
	e := errs.From(err)
	if e.Code != errs.CodeValidation || e.Status != http.StatusBadRequest {
		t.Fatalf("期望 validation_failed/400，实际 %s/%d", e.Code, e.Status)
	}
}

func TestNormalizeTimezone(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"上海", "Asia/Shanghai", "Asia/Shanghai"},
		{"UTC", "UTC", "UTC"},
		{"带正号", "Etc/GMT+5", "Etc/GMT+5"},
		{"带负号", "Etc/GMT-9", "Etc/GMT-9"},
		{"去除空白", " America/New_York ", "America/New_York"},
		{"多段路径", "America/Argentina/Buenos_Aires", "America/Argentina/Buenos_Aires"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := normalizeTimezone(c.input)
			if err != nil {
				t.Fatalf("不应报错: %v", err)
			}
			if got != c.want {
				t.Fatalf("期望 %q，实际 %q", c.want, got)
			}
		})
	}
}

func TestNormalizeTimezoneRejectsInvalid(t *testing.T) {
	long := "A"
	for len(long) <= maxTimezoneLen {
		long += "a"
	}
	cases := []struct {
		name  string
		input string
	}{
		{"空字符串", ""},
		{"只有空白", "   "},
		{"Local 依赖运行机器", "Local"},
		{"浏览器可能不支持的特殊条目", "Factory"},
		{"无区域前缀的缩写", "EST"},
		{"不存在", "Mars/Olympus_Mons"},
		{"相对路径", "../../etc/passwd"},
		{"缺少时区数据库", "Asia"},
		{"带空格", "Asia/Shang hai"},
		{"超长", long},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := normalizeTimezone(c.input); err == nil {
				t.Fatal("期望校验失败，实际通过")
			} else {
				requireValidation(t, err)
			}
		})
	}
}

// Add 的入参校验必须先于数据库访问，零值 Service 也能安全验证。
func TestAddRejectsInvalidTimezoneBeforeRepo(t *testing.T) {
	svc := &Service{}
	for _, input := range []string{"", "Local", "Mars/Olympus_Mons"} {
		if _, err := svc.Add(t.Context(), "user", input); err == nil {
			t.Fatalf("%q 应被拒绝", input)
		} else {
			requireValidation(t, err)
		}
	}
}

func TestDeleteRejectsBadID(t *testing.T) {
	svc := &Service{}
	err := svc.Delete(t.Context(), "user", "not-a-uuid")
	if err == nil {
		t.Fatal("期望 404 not_found，实际没有报错")
	}
	e := errs.From(err)
	if e.Code != errs.CodeNotFound || e.Status != http.StatusNotFound {
		t.Fatalf("期望 not_found/404，实际 %s/%d", e.Code, e.Status)
	}
}

func TestZonesResponseJSON(t *testing.T) {
	raw, err := json.Marshal(toZoneResponse(Zone{ID: "zone-1", Timezone: "Asia/Shanghai"}))
	if err != nil {
		t.Fatalf("序列化响应失败: %v", err)
	}
	var got struct {
		ID       string `json:"id"`
		Timezone string `json:"timezone"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("反序列化响应失败: %v", err)
	}
	if got.ID != "zone-1" || got.Timezone != "Asia/Shanghai" {
		t.Fatalf("JSON 契约不符: %+v", got)
	}
}
