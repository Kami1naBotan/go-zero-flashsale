package logic

import (
	"context"
	"errors"
	"flashsale/services/product/rpc/internal/model"
	"net/http"
	"strings"
	"time"

	"flashsale/services/product/rpc/internal/svc"
	productpb "flashsale/services/product/rpc/pb"

	"gorm.io/gorm"
)

func List(ctx context.Context, s *svc.ServiceContext, in *productpb.ProductListRequest) (*productpb.ProductListResponse, error) {
	page, size := normalizePage(in.CurrentPage, in.PageSize)

	var total int64
	if err := s.DB.WithContext(ctx).Model(&model.Product{}).Count(&total).Error; err != nil {
		return nil, err
	}

	var rows []model.Product
	offset := int((page - 1) * size)
	limit := int(size)
	if err := s.DB.WithContext(ctx).Order("id desc").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}

	resp := &productpb.ProductListResponse{
		Code:     http.StatusOK,
		Msg:      "查询成功",
		Total:    int32(total),
		Current:  page,
		PageSize: size,
	}
	for _, row := range rows {
		resp.Products = append(resp.Products, toPB(row))
	}
	return resp, nil
}

func Add(ctx context.Context, s *svc.ServiceContext, in *productpb.ProductAddRequest) (*productpb.CommonResponse, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || in.Price <= 0 || in.Num < 0 {
		return &productpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "商品名称、价格或库存不合法",
		}, nil
	}

	row := model.Product{
		Name:          name,
		Price:         float64(in.Price),
		StockQuantity: int(in.Num),
		Unit:          in.Unit,
		ImageURL:      in.Pic,
		Description:   in.Desc,
		CreatedAt:     time.Now(),
	}

	if err := s.DB.WithContext(ctx).Create(&row).Error; err != nil {
		return &productpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "添加商品失败",
		}, err
	}

	invalidateProductCache(ctx, s, int32(row.ID))
	return &productpb.CommonResponse{
		Code: http.StatusOK,
		Msg:  "添加商品成功",
	}, nil
}

func Delete(ctx context.Context, s *svc.ServiceContext, in *productpb.ProductDeleteRequest) (*productpb.CommonResponse, error) {
	if in.Id <= 0 {
		return &productpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "商品ID错误",
		}, nil
	}

	var used int64
	if err := s.DB.WithContext(ctx).Table("flash_sales").Where("product_id=?", in.Id).Count(&used).Error; err != nil {
		return nil, err
	}
	if used > 0 {
		return &productpb.CommonResponse{
			Code: http.StatusConflict,
			Msg:  "商品已被秒杀活动引用，不能删除",
		}, nil
	}

	res := s.DB.WithContext(ctx).Delete(&model.Product{}, in.Id)
	if res.Error != nil {
		return &productpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "商品删除失败",
		}, res.Error
	}
	if res.RowsAffected == 0 {
		return &productpb.CommonResponse{
			Code: http.StatusNotFound,
			Msg:  "商品不存在",
		}, nil
	}

	invalidateProductCache(ctx, s, in.Id)

	return &productpb.CommonResponse{
		Code: http.StatusOK,
		Msg:  "商品删除成功",
	}, nil
}

func Update(ctx context.Context, s *svc.ServiceContext, in *productpb.ProductUpdateRequest) (*productpb.CommonResponse, error) {
	if in.Id <= 0 || strings.TrimSpace(in.Name) == "" || in.Price <= 0 || in.Num <= 0 {
		return &productpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "商品参数不合法",
		}, nil
	}

	var row model.Product
	err := s.DB.WithContext(ctx).First(&row, in.Id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &productpb.CommonResponse{
			Code: http.StatusNotFound,
			Msg:  "商品不存在",
		}, nil
	}
	if err != nil {
		return nil, err
	}

	if int(in.Num) != row.StockQuantity {
		var protected int64
		if err := s.DB.WithContext(ctx).Table("flash_sales").Where("product_id=? AND status = 0 AND end_time > ?", in.Id, time.Now()).Count(&protected).Error; err != nil {
			return nil, err
		}
		if protected > 0 {
			return &productpb.CommonResponse{
				Code: http.StatusConflict,
				Msg:  "商品存在未结束的秒杀活动，不能直接修改库存",
			}, nil
		}
	}

	row.Name = strings.TrimSpace(in.Name)
	row.Price = float64(in.Price)
	row.StockQuantity = int(in.Num)
	row.Unit = strings.TrimSpace(in.Unit)
	row.Description = strings.TrimSpace(in.Desc)
	if strings.TrimSpace(in.Pic) != "" {
		row.ImageURL = strings.TrimSpace(in.Pic)
	}

	if err := s.DB.WithContext(ctx).Save(&row).Error; err != nil {
		return &productpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "更新商品失败",
		}, err
	}

	invalidateProductCache(ctx, s, in.Id)

	return &productpb.CommonResponse{
		Code: http.StatusOK,
		Msg:  "更新商品成功",
	}, nil
}

func Get(ctx context.Context, s *svc.ServiceContext, in *productpb.ProductGetRequest) (*productpb.ProductGetResponse, error) {
	if in.Id <= 0 {
		return &productpb.ProductGetResponse{
			Code: http.StatusBadRequest,
			Msg:  "商品ID错误",
		}, nil
	}

	row, err := loadProductCacheAside(ctx, s, in.Id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &productpb.ProductGetResponse{
			Code: http.StatusNotFound,
			Msg:  "商品不存在",
		}, nil
	}
	if err != nil {
		return &productpb.ProductGetResponse{
			Code: http.StatusInternalServerError,
			Msg:  "查询商品失败",
		}, err
	}

	return &productpb.ProductGetResponse{
		Code:    200,
		Msg:     "查询成功",
		Product: toPB(*row),
	}, nil
}

func normalizePage(page, size int32) (int32, int32) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 10
	}
	return page, size
}

func toPB(row model.Product) *productpb.Product {
	return &productpb.Product{
		Id:         int32(row.ID),
		Name:       row.Name,
		Price:      float32(row.Price),
		Num:        int32(row.StockQuantity),
		Unit:       row.Unit,
		Pic:        row.ImageURL,
		Desc:       row.Description,
		CreateTime: row.CreatedAt.Format("2006-01-02 15:04:05"),
	}
}
