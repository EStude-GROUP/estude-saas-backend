package httpapi

import (
	"regexp"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const revenueZone = "Asia/Ho_Chi_Minh"

type revenueRange struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Granularity string `json:"granularity"`
	Buckets     int    `json:"buckets"`
}

type revenueSummary struct {
	Total          int64 `json:"total"`
	Orders         int64 `json:"orders"`
	PreviousTotal  int64 `json:"previousTotal"`
	PreviousOrders int64 `json:"previousOrders"`
	PendingOrders  int64 `json:"pendingOrders"`
}

type revenuePoint struct {
	Key            string `json:"key"`
	Amount         int64  `json:"amount"`
	Orders         int64  `json:"orders"`
	PreviousKey    string `json:"previousKey"`
	PreviousAmount int64  `json:"previousAmount"`
}

type revenueGroup struct {
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
	Orders int64  `json:"orders"`
}

type revenueReport struct {
	Range      revenueRange   `json:"range"`
	Plan       string         `json:"plan"`
	Kind       string         `json:"kind"`
	Summary    revenueSummary `json:"summary"`
	Series     []revenuePoint `json:"series"`
	ByPlan     []revenueGroup `json:"byPlan"`
	ByKind     []revenueGroup `json:"byKind"`
	TopSchools []revenueGroup `json:"topSchools"`
}

var planCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// Revenue counts an order once it is PAID, using the amount PayOS confirmed (falling
// back to the order amount), bucketed by Vietnam calendar day or month. The previous
// period is the same number of buckets immediately before the range, index-aligned so
// the console can overlay it on the current series.
func (s *Server) billingRevenueRoute(protected *gin.RouterGroup) {
	protected.GET("/billing/revenue", func(c *gin.Context) {
		zone, err := time.LoadLocation(revenueZone)
		if err != nil {
			HandleError(c, err)
			return
		}
		today := time.Now().In(zone)
		today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, zone)
		parse := func(name string, fallback time.Time) (time.Time, bool) {
			raw := c.Query(name)
			if raw == "" {
				return fallback, true
			}
			value, err := time.ParseInLocation("2006-01-02", raw, zone)
			return value, err == nil
		}
		to, okTo := parse("to", today)
		from, okFrom := parse("from", time.Date(today.Year(), today.Month()-11, 1, 0, 0, 0, 0, zone))
		if !okTo || !okFrom || from.After(to) || to.After(today.AddDate(0, 0, 1)) || to.Sub(from) > 1100*24*time.Hour {
			HandleError(c, saas.ErrInvalid)
			return
		}
		granularity := c.Query("granularity")
		if granularity == "" {
			granularity = "month"
			if to.Sub(from) <= 92*24*time.Hour {
				granularity = "day"
			}
		}
		if granularity != "day" && granularity != "month" {
			HandleError(c, saas.ErrInvalid)
			return
		}
		kind, plan := c.Query("kind"), c.Query("plan")
		if (kind != "" && kind != "NEW" && kind != "RENEW" && kind != "UPGRADE") || (plan != "" && !planCodePattern.MatchString(plan)) {
			HandleError(c, saas.ErrInvalid)
			return
		}
		if granularity == "month" {
			from = time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, zone)
			to = time.Date(to.Year(), to.Month()+1, 0, 0, 0, 0, 0, zone)
		}
		if granularity == "day" && to.Sub(from) > 366*24*time.Hour {
			HandleError(c, saas.ErrInvalid)
			return
		}
		db := s.DB.WithContext(c.Request.Context())
		report := revenueReport{Plan: plan, Kind: kind, Series: []revenuePoint{}, ByPlan: []revenueGroup{}, ByKind: []revenueGroup{}, TopSchools: []revenueGroup{}}
		current, err := revenueSeries(db, from, to, granularity, plan, kind)
		if err != nil {
			HandleError(c, err)
			return
		}
		// Shift the whole window back by its own length so both series share bucket indexes.
		buckets := len(current)
		var prevFrom, prevTo time.Time
		if granularity == "month" {
			prevFrom = from.AddDate(0, -buckets, 0)
			prevTo = time.Date(from.Year(), from.Month(), 0, 0, 0, 0, 0, zone)
		} else {
			prevFrom = from.AddDate(0, 0, -buckets)
			prevTo = from.AddDate(0, 0, -1)
		}
		previous, err := revenueSeries(db, prevFrom, prevTo, granularity, plan, kind)
		if err != nil {
			HandleError(c, err)
			return
		}
		for i, point := range current {
			if i < len(previous) {
				point.PreviousKey = previous[i].Key
				point.PreviousAmount = previous[i].Amount
				report.Summary.PreviousTotal += previous[i].Amount
				report.Summary.PreviousOrders += previous[i].Orders
			}
			report.Summary.Total += point.Amount
			report.Summary.Orders += point.Orders
			report.Series = append(report.Series, point)
		}
		report.Range = revenueRange{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Granularity: granularity, Buckets: buckets}

		const paid = "COALESCE(o.paid_amount,o.amount)"
		window := `o.status='PAID' AND o.paid_at >= (?::date)::timestamp AT TIME ZONE ? AND o.paid_at < ((?::date) + 1)::timestamp AT TIME ZONE ?
			AND (?='' OR o.kind=?) AND (?='' OR o.plan_id=(SELECT id FROM platform.plans WHERE code=?))`
		args := []any{report.Range.From, revenueZone, report.Range.To, revenueZone, kind, kind, plan, plan}
		if err := db.Raw(`SELECT p.name AS label, SUM(`+paid+`) AS amount, count(*) AS orders
			FROM platform.billing_orders o JOIN platform.plans p ON p.id=o.plan_id
			WHERE `+window+` GROUP BY p.name ORDER BY amount DESC,label`, args...).Scan(&report.ByPlan).Error; err != nil {
			HandleError(c, err)
			return
		}
		if err := db.Raw(`SELECT o.kind AS label, SUM(`+paid+`) AS amount, count(*) AS orders
			FROM platform.billing_orders o WHERE `+window+` GROUP BY o.kind ORDER BY amount DESC,label`, args...).Scan(&report.ByKind).Error; err != nil {
			HandleError(c, err)
			return
		}
		if err := db.Raw(`SELECT COALESCE(t.name,o.school_name,'') AS label, SUM(`+paid+`) AS amount, count(*) AS orders
			FROM platform.billing_orders o LEFT JOIN platform.tenants t ON t.id=o.tenant_id
			WHERE `+window+` GROUP BY COALESCE(t.name,o.school_name,'') ORDER BY amount DESC,label LIMIT 5`, args...).Scan(&report.TopSchools).Error; err != nil {
			HandleError(c, err)
			return
		}
		if err := db.Raw(`SELECT count(*) FROM platform.billing_orders o WHERE o.status='PENDING' AND o.expires_at > now()`).Scan(&report.Summary.PendingOrders).Error; err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, report)
	})
}

func revenueSeries(db *gorm.DB, from, to time.Time, granularity, plan, kind string) ([]revenuePoint, error) {
	format, step := "YYYY-MM-DD", "1 day"
	if granularity == "month" {
		format, step = "YYYY-MM", "1 month"
	}
	rows := []revenuePoint{}
	err := db.Raw(`
		SELECT to_char(g, ?) AS key, COALESCE(SUM(COALESCE(o.paid_amount,o.amount)),0) AS amount, count(o.id) AS orders
		FROM generate_series(date_trunc(?, ?::timestamp), date_trunc(?, ?::timestamp), ?::interval) g
		LEFT JOIN platform.billing_orders o
		  ON o.status='PAID' AND date_trunc(?, o.paid_at AT TIME ZONE ?) = g
		 AND (?='' OR o.kind=?) AND (?='' OR o.plan_id=(SELECT id FROM platform.plans WHERE code=?))
		GROUP BY g ORDER BY g`,
		format, granularity, from.Format("2006-01-02"), granularity, to.Format("2006-01-02"), step,
		granularity, revenueZone, kind, kind, plan, plan).Scan(&rows).Error
	return rows, err
}
