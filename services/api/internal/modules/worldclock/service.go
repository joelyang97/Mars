package worldclock

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
)

const (
	maxZones       = 12
	maxTimezoneLen = 64
)

// IANA 时区名只包含 ASCII 字母、数字、下划线、斜杠和正负号；
// 具体合法性仍交给 time.LoadLocation 判断。
var timezonePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-/]*$`)

type Service struct {
	repo *Repo
}

func NewService(repo *Repo) *Service { return &Service{repo: repo} }

func (s *Service) Zones(ctx context.Context, userID string) ([]Zone, error) {
	zones, err := s.repo.Zones(ctx, userID)
	if err != nil {
		return nil, errs.Internal(fmt.Errorf("查询世界时钟时区: %w", err))
	}
	return zones, nil
}

func (s *Service) Add(ctx context.Context, userID, raw string) (Zone, error) {
	timezone, err := normalizeTimezone(raw)
	if err != nil {
		return Zone{}, err
	}

	zone := Zone{ID: uuid.NewString(), Timezone: timezone}
	if err := s.repo.CreateZone(ctx, zone, userID, maxZones); err != nil {
		if errors.Is(err, ErrLimit) {
			return Zone{}, errs.New(errs.CodeConflict, http.StatusConflict,
				fmt.Sprintf("最多添加 %d 个时区", maxZones))
		}
		if errors.Is(err, ErrDuplicate) {
			return Zone{}, errs.New(errs.CodeConflict, http.StatusConflict, "该时区已添加")
		}
		return Zone{}, errs.Internal(fmt.Errorf("创建世界时钟时区: %w", err))
	}
	return zone, nil
}

func (s *Service) Delete(ctx context.Context, userID, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return errs.New(errs.CodeNotFound, http.StatusNotFound, "时区不存在")
	}
	if err := s.repo.DeleteZone(ctx, userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return errs.New(errs.CodeNotFound, http.StatusNotFound, "时区不存在")
		}
		return errs.Internal(fmt.Errorf("删除世界时钟时区: %w", err))
	}
	return nil
}

func normalizeTimezone(raw string) (string, error) {
	timezone := strings.TrimSpace(raw)
	if timezone == "" {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "timezone 不能为空")
	}
	if len(timezone) > maxTimezoneLen {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "timezone 不能超过 64 个字符")
	}
	if !timezonePattern.MatchString(timezone) {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "timezone 必须是合法的 IANA 时区名")
	}
	// 仅放行 UTC/GMT 或带斜杠的 Area/Location 标准 IANA 时区，
	// 挡掉 Local（随宿主机漂移）和 Factory/EST 等浏览器 Intl 可能不支持的特殊条目。
	if timezone != "UTC" && timezone != "GMT" && !strings.Contains(timezone, "/") {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "timezone 必须是合法的 IANA 时区名")
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "timezone 不是有效的 IANA 时区")
	}
	return location.String(), nil
}
