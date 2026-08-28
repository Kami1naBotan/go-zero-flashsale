package logic

import (
	"context"
	"errors"
	"flashsale/services/seckill/rpc/internal/model"
	"flashsale/services/seckill/rpc/internal/svc"
	seckillpb "flashsale/services/seckill/rpc/pb"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

func List(ctx context.Context, s *svc.ServiceContext, in *seckillpb.SeckillListRequest) (*seckillpb.SeckillListResponse, error) {
	page, size := normalizePage(in.CurrentPage, in.PageSize, 10)

	var total int64
	if err := s.DB.WithContext(ctx).Model(&model.Seckill{}).Count(&total).Error; err != nil {
		return nil, err
	}

	var rows []struct {
		model.Seckill
		ProductName string `json:"product_name"`
	}

	offset := int((page - 1) * size)
	limit := int(size)

	err := s.DB.WithContext(ctx).Table("flash_sales s").
		Select("s.*,p.name AS product_name").
		Joins("JOIN products p ON p.id = s.product_id").
		Order("s.id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}

	resp := &seckillpb.SeckillListResponse{
		Code:     http.StatusOK,
		Msg:      "查询成功",
		Total:    int32(total),
		Current:  page,
		PageSize: size,
	}
	for _, row := range rows {
		resp.Seckills = append(resp.Seckills, &seckillpb.Seckill{
			Id:         int32(row.ID),
			Name:       row.Name,
			Price:      float32(row.Price),
			Num:        int32(row.Num),
			Pid:        int32(row.ProductID),
			Pname:      row.ProductName,
			StartTime:  row.StartTime.Format("2006-01-02 15:04:05"),
			EndTime:    row.EndTime.Format("2006-01-02 15:04:05"),
			CreateTime: row.CreateTime.Format("2006-01-02 15:04:05"),
		})
	}

	return resp, nil
}

func Products(ctx context.Context, s *svc.ServiceContext, _ *seckillpb.ProductOptionsRequest) (*seckillpb.ProductOptionsResponse, error) {
	var rows []struct {
		ID   int32
		Name string
	}
	if err := s.DB.WithContext(ctx).Table("products").Select("id,name").Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}

	resp := &seckillpb.ProductOptionsResponse{
		Code: http.StatusOK,
		Msg:  "查询成功",
	}
	for _, row := range rows {
		resp.Products = append(resp.Products, &seckillpb.ProductOption{
			Id:    row.ID,
			Pname: row.Name,
		})
	}
	return resp, nil
}

func Add(ctx context.Context, s *svc.ServiceContext, in *seckillpb.SeckillAddRequest) (*seckillpb.CommonResponse, error) {
	if invalid := validateSeckillInput(ctx, s, in.Name, in.Price, in.Num, in.Pid); invalid != nil {
		return invalid, nil
	}

	startTime, endTime, invalid := parseWindow(in.StartTime, in.EndTime)
	if invalid != nil {
		return invalid, nil
	}

	row := model.Seckill{
		Name:       strings.TrimSpace(in.Name),
		Price:      float64(in.Price),
		Num:        int(in.Num),
		ProductID:  int64(in.Pid),
		StartTime:  startTime,
		EndTime:    endTime,
		Status:     0,
		CreateTime: time.Now(),
	}

	if err := s.DB.WithContext(ctx).Create(&row).Error; err != nil {
		return &seckillpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "添加秒杀活动失败",
		}, err
	}
	if err := cacheAdmissionStock(ctx, s, int32(row.ID), row.Num, row.EndTime); err != nil {
		_ = s.DB.WithContext(ctx).Delete(row).Error
		return &seckillpb.CommonResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "库存缓存初始化失败",
		}, err
	}
	return &seckillpb.CommonResponse{
		Code: 200,
		Msg:  "添加成功",
	}, nil
}

func Delete(ctx context.Context, s *svc.ServiceContext, in *seckillpb.SeckillDeleteRequest) (*seckillpb.CommonResponse, error) {
	if in.Id <= 0 {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "活动ID错误",
		}, nil
	}

	var row model.Seckill
	err := s.DB.WithContext(ctx).First(&row, in.Id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &seckillpb.CommonResponse{
			Code: http.StatusNotFound,
			Msg:  "活动不存在",
		}, nil
	}
	if err != nil {
		return nil, err
	}

	if !time.Now().Before(row.StartTime) {
		return &seckillpb.CommonResponse{
			Code: http.StatusConflict,
			Msg:  "活动已开始，不能删除",
		}, nil
	}

	var orderCount int64
	if err := s.DB.WithContext(ctx).Model(&model.Order{}).Where("flash_sale_id=?", in.Id).Count(&orderCount).Error; err != nil {
		return nil, err
	}

	if orderCount > 0 {
		return &seckillpb.CommonResponse{
			Code: http.StatusConflict,
			Msg:  "活动已有订单，不能删除",
		}, nil
	}

	if err := s.DB.WithContext(ctx).Delete(&row).Error; err != nil {
		return &seckillpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "删除失败",
		}, nil
	}
	_ = s.Redis.Del(ctx, seckillStockKey(in.Id)).Err()
	return &seckillpb.CommonResponse{
		Code: 200,
		Msg:  "删除成功",
	}, nil
}

func Update(ctx context.Context, s *svc.ServiceContext, in *seckillpb.SeckillUpdateRequest) (*seckillpb.CommonResponse, error) {
	if in.Id <= 0 {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "活动ID错误",
		}, nil
	}
	if invalid := validateSeckillInput(ctx, s, in.Name, in.Price, in.Num, in.Pid); invalid != nil {
		return invalid, nil
	}

	startTime, endTime, invalid := parseWindow(in.StartTime, in.EndTime)
	if invalid != nil {
		return invalid, nil
	}

	var row model.Seckill
	err := s.DB.WithContext(ctx).First(&row, in.Id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &seckillpb.CommonResponse{
			Code: http.StatusNotFound,
			Msg:  "活动不存在",
		}, nil
	}
	if err != nil {
		return nil, err
	}
	if !time.Now().Before(row.StartTime) {
		return &seckillpb.CommonResponse{
			Code: http.StatusConflict,
			Msg:  "活动已开始，不能修改库存、价格或时间",
		}, nil
	}

	row.Name = strings.TrimSpace(in.Name)
	row.Price = float64(in.Price)
	row.Num = int(in.Num)
	row.ProductID = int64(in.Pid)
	row.StartTime = startTime
	row.EndTime = endTime

	if err := s.DB.WithContext(ctx).Save(&row).Error; err != nil {
		return &seckillpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "更新活动失败",
		}, nil
	}
	if err := cacheAdmissionStock(ctx, s, in.Id, row.Num, row.EndTime); err != nil {
		return &seckillpb.CommonResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "活动已更新，但 Redis 库存刷新失败",
		}, err
	}
	return &seckillpb.CommonResponse{
		Code: http.StatusOK,
		Msg:  "更新活动成功",
	}, nil
}

func Get(ctx context.Context, s *svc.ServiceContext, in *seckillpb.SeckillGetRequest) (*seckillpb.SeckillGetResponse, error) {
	if in.Id <= 0 {
		return &seckillpb.SeckillGetResponse{
			Code: http.StatusBadRequest,
			Msg:  "活动ID错误",
		}, nil
	}

	row, err := loadDetail(ctx, s, in.Id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &seckillpb.SeckillGetResponse{
			Code: http.StatusNotFound,
			Msg:  "活动不存在",
		}, nil
	}

	var options []struct {
		ID   int32
		Name string
	}

	if err := s.DB.WithContext(ctx).Table("products").Select("id,name").Where("id <> ?", row.ProductID).Order("id DESC").Find(&options).Error; err != nil {
		return nil, err
	}

	resp := &seckillpb.SeckillGetResponse{
		Code:    http.StatusOK,
		Msg:     "查询成功",
		Seckill: detailToPB(row),
	}

	for _, option := range options {
		resp.ProductsNo = append(resp.ProductsNo, &seckillpb.ProductOption{
			Id:    option.ID,
			Pname: option.Name,
		})
	}

	return resp, nil
}

func FrontList(ctx context.Context, s *svc.ServiceContext, in *seckillpb.FrontSeckillListRequest) (*seckillpb.FrontSeckillListResponse, error) {
	page, size := normalizePage(in.CurrentPage, in.PageSize, 8)
	now := time.Now()

	var total int64
	if err := s.DB.WithContext(ctx).Model(&model.Seckill{}).Where("status = 0 AND start_time <= ? AND end_time >= ?", now, now).Count(&total).Error; err != nil {
		return nil, err
	}

	var rows []seckillDetailRow
	offset := int((page - 1) * size)
	limit := int(size)
	err := s.DB.WithContext(ctx).Table("flash_sales s").
		Select("s.*,p.name AS pname, p.image_url, p.price AS pprice, p.description AS pdesc, p.unit").
		Joins("JOIN products p ON p.id = s.product_id").
		Where("s.status = 0 AND s.start_time <= ? AND s.end_time >= ?", now, now).
		Order("s.id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}

	totalPage := int32(0)
	if total > 0 {
		totalPage = int32(total+int64(size)-1) / int32(size)
	}

	resp := &seckillpb.FrontSeckillListResponse{
		Code:      http.StatusOK,
		Msg:       "查询成功",
		Current:   page,
		PageSize:  size,
		TotalPage: totalPage,
	}

	for _, row := range rows {
		resp.SeckillList = append(resp.SeckillList, detailToPB(row))
	}

	return resp, nil
}

func FrontDetail(ctx context.Context, s *svc.ServiceContext, in *seckillpb.SeckillGetRequest) (*seckillpb.FrontSeckillDetailResponse, error) {
	row, err := loadDetail(ctx, s, in.Id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &seckillpb.FrontSeckillDetailResponse{
			Code: http.StatusNotFound,
			Msg:  "活动不存在",
		}, nil
	}
	if err != nil {
		return &seckillpb.FrontSeckillDetailResponse{
			Code: http.StatusInternalServerError,
			Msg:  "查询活动失败",
		}, err
	}

	return &seckillpb.FrontSeckillDetailResponse{
		Code:    http.StatusOK,
		Msg:     "查询活动成功",
		Seckill: detailToPB(row),
	}, nil
}
