package logic

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flashsale/services/seckill/rpc/internal/model"
	"flashsale/services/seckill/rpc/internal/svc"
	seckillpb "flashsale/services/seckill/rpc/pb"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

type cachedOrderResult struct {
	Code    int32  `json:"code"`
	Msg     string `json:"msg"`
	OrderID string `json:"order_id,omitempty"`
	Status  string `json:"status,omitempty"`
}

type seckillDetailRow struct {
	model.Seckill
	Pname  string  `gorm:"column:pname"`
	Pic    string  `gorm:"column:image_url"`
	PPrice float64 `gorm:"column:pprice"`
	PDesc  string  `gorm:"column:pdesc"`
	Unit   string  `gorm:"column:unit"`
}

func normalizePage(page, size, fallback int32) (int32, int32) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = fallback
	}
	return page, size
}

func loadDetail(ctx context.Context, s *svc.ServiceContext, id int32) (seckillDetailRow, error) {
	var row seckillDetailRow
	if id <= 0 {
		return row, gorm.ErrRecordNotFound
	}
	err := s.DB.WithContext(ctx).Table("flash_sales s").
		Select("s.*, p.name AS pname, p.image_url, p.price AS pprice, p.description AS pdesc, p.unit").
		Joins("JOIN products p ON p.id = s.product_id").
		Where("s.id = ?", id).Take(&row).Error
	return row, err
}

func detailToPB(row seckillDetailRow) *seckillpb.Seckill {
	return &seckillpb.Seckill{
		Id:         int32(row.ID),
		Name:       row.Name,
		Price:      float32(row.Price),
		Num:        int32(row.Num),
		Pid:        int32(row.ProductID),
		Pname:      row.Pname,
		StartTime:  row.StartTime.Format("2006-01-02 15:04:05"),
		EndTime:    row.EndTime.Format("2006-01-02 15:04:05"),
		CreateTime: row.CreateTime.Format("2006-01-02 15:04:05"),
		Pic:        row.Pic,
		PPrice:     float32(row.PPrice),
		Pdesc:      row.PDesc,
		Unit:       row.Unit,
	}
}

func validateSeckillInput(ctx context.Context, s *svc.ServiceContext, name string, price float32, num, productID int32) *seckillpb.CommonResponse {
	if strings.TrimSpace(name) == "" {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "活动名不能为空",
		}
	}
	if price <= 0 {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "秒杀价格必须大于0",
		}
	}
	if num <= 0 {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "秒杀库存必须大于0",
		}
	}
	if productID <= 0 {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "商品不能为空",
		}
	}

	var product struct {
		ID    int64
		Num   int `gorm:"column:stock_quantity"`
		Price float64
	}
	err := s.DB.WithContext(ctx).Table("products").Select("id, stock_quantity, price").Where("id = ?", productID).Take(&product).Error
	if err != nil {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "商品不存在",
		}
	}
	if int(num) > product.Num {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "秒杀库存不能大于商品库存",
		}
	}
	if float64(price) > product.Price {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "秒杀价格不能高于商品原价",
		}
	}
	return nil
}

func parseWindow(startTest, endText string) (time.Time, time.Time, *seckillpb.CommonResponse) {
	startTime, err := time.ParseInLocation("2006-01-02 15:04:05", startTest, time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "开始时间格式错误",
		}
	}

	endTime, err := time.ParseInLocation("2006-01-02 15:04:05", endText, time.Local)
	if err != nil || !endTime.After(startTime) {
		return time.Time{}, time.Time{}, &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "结束时间格式错误",
		}
	}
	if !endTime.After(time.Now()) {
		return time.Time{}, time.Time{}, &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "结束时间必须晚于当前时间",
		}
	}

	return startTime, endTime, nil
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func seckillStockKey(id int32) string {
	return fmt.Sprintf("flashsale:stock:%d", id)
}

func orderClaimKey(email string, id int32) string {
	return fmt.Sprintf("flashsale:order:claim:%s:%d", strings.ToLower(strings.TrimSpace(email)), id)
}

func orderResultKey(email string, id int32) string {
	return fmt.Sprintf("flashsale:order-result:%s:%d", strings.ToLower(strings.TrimSpace(email)), id)
}

func stockCompensationKey(messageID string) string {
	return "flashsale:stock-compensation:" + messageID
}

func cacheAdmissionStock(ctx context.Context, s *svc.ServiceContext, id int32, stock int, endTime time.Time) error {
	if stock < 0 {
		stock = 0
	}
	return s.Redis.Set(ctx, seckillStockKey(id), stock, admissionTTL(s, endTime)).Err()
}

func setResult(ctx context.Context, s *svc.ServiceContext, email string, id int32, result cachedOrderResult) {
	b, err := json.Marshal(&result)
	if err != nil {
		return
	}

	ttl := s.Config.ResultTTL
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}

	_ = s.Redis.Set(ctx, orderResultKey(email, id), b, ttl).Err()
}

func releaseClaim(ctx context.Context, s *svc.ServiceContext, email string, id int32) {
	_ = s.Redis.Del(ctx, orderClaimKey(email, id)).Err()
}
