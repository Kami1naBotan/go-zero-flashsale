package handler

import (
	productpb "flashsale/services/product/rpc/pb"
	seckillpb "flashsale/services/seckill/rpc/pb"
	"net/http"
)

func statusFromCode(code int32) int {
	status := int(code)
	if status < 100 || status > 599 {
		return http.StatusOK
	}
	return status
}

func productView(p *productpb.Product) map[string]any {
	if p == nil {
		return nil
	}
	return map[string]any{
		"id":             p.Id,
		"name":           p.Name,
		"price":          p.Price,
		"stock_quantity": p.Num,
		"unit":           p.Unit,
		"image_url":      p.Pic,
		"description":    p.Desc,
		"created_at":     p.CreateTime,
	}
}

func flashSaleView(item *seckillpb.Seckill) map[string]any {
	if item == nil {
		return nil
	}
	return map[string]any{
		"id":                  item.Id,
		"name":                item.Name,
		"price":               item.Price,
		"stock_quantity":      item.Num,
		"product_id":          item.Pid,
		"product_name":        item.Pname,
		"start_time":          item.StartTime,
		"end_time":            item.EndTime,
		"created_at":          item.CreateTime,
		"image_url":           item.Pic,
		"product_price":       item.PPrice,
		"product_description": item.Pdesc,
		"unit":                item.Unit,
	}
}
