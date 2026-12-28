package demo

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

var errObject = errors.New("离线演示中没有该实例、库或表")

type column struct{ name, kind, label string }
type tableData struct {
	db, name, label, index string
	restricted             bool
	columns                []column
	rows                   [][]string
}

func lookup(db, table string) (tableData, error) {
	for _, t := range catalog {
		if t.db == db && t.name == table {
			return t, nil
		}
	}
	return tableData{}, errObject
}

var catalog = fixtures()

func fixtures() []tableData {
	customers := tableData{
		db: "commerce", name: "customers", label: "客户资料", index: "city",
		columns: []column{
			{"customer_id", "bigint unsigned", "客户编号"}, {"customer", "varchar(40)", "姓名"},
			{"city", "varchar(40)", "城市"}, {"tier", "varchar(16)", "会员等级"},
		},
		rows: [][]string{
			{"61001", "林知夏", "杭州", "金卡"}, {"61002", "周明远", "上海", "银卡"}, {"61003", "陈一帆", "深圳", "普通"},
			{"61004", "许安然", "成都", "银卡"}, {"61005", "顾言", "北京", "金卡"}, {"61006", "陆思齐", "武汉", "普通"},
			{"61007", "宋予宁", "苏州", "普通"}, {"61008", "沈文博", "南京", "银卡"}, {"61009", "韩佳音", "西安", "金卡"},
			{"61010", "郑可欣", "广州", "普通"}, {"61011", "方牧", "重庆", "银卡"}, {"61012", "唐晓满", "厦门", "普通"},
		},
	}
	orders := tableData{
		db: "commerce", name: "orders", label: "商城订单", index: "created_at",
		columns: []column{
			{"order_id", "bigint unsigned", "订单编号"}, {"customer", "varchar(40)", "客户姓名"},
			{"city", "varchar(40)", "收货城市"}, {"status", "varchar(16)", "订单状态"},
			{"amount", "decimal(12,2)", "订单金额（元）"}, {"created_at", "datetime", "下单时间"},
		},
	}
	statuses := []string{"已完成", "已发货", "待付款", "已完成", "已付款", "已取消", "已完成", "已发货", "已付款"}
	amounts := []string{"328.00", "1280.50", "89.90", "459.00", "662.80", "168.00", "2399.00", "79.80", "129.50", "319.00", "219.99", "1024.00", "39.90"}
	start := time.Date(2026, 12, 25, 18, 42, 17, 0, time.UTC)
	for i := range 24 {
		contact := customers.rows[i%len(customers.rows)]
		id := strconv.FormatInt(2026122500000836291-int64(i*37), 10)
		created := start.Add(-time.Duration(4873*i+149*i%1373) * time.Second)
		orders.rows = append(orders.rows, []string{
			id, contact[1], contact[2], statuses[i%len(statuses)], amounts[i%len(amounts)], created.Format(time.DateTime),
		})
	}
	products := tableData{
		db: "commerce", name: "products", label: "商品目录", index: "category",
		columns: []column{
			{"product_id", "bigint unsigned", "商品编号"}, {"name", "varchar(80)", "商品名称"},
			{"category", "varchar(32)", "分类"}, {"price", "decimal(10,2)", "单价（元）"}, {"stock", "int", "库存"},
		},
		rows: [][]string{
			{"40101", "轻量双肩包", "出行", "328.00", "136"}, {"40102", "降噪头戴耳机", "数码", "1280.50", "63"},
			{"40103", "陶瓷随行杯", "家居", "89.90", "125"}, {"40104", "多功能充电座", "数码", "459.00", "18"},
			{"40105", "模块化书架", "家居", "662.80", "9"}, {"40106", "便携阅读灯", "家居", "168.00", "110"},
		},
	}
	refunds := tableData{
		db: "commerce", name: "refunds", label: "退款记录", index: "order_id", restricted: true,
		columns: []column{
			{"refund_id", "bigint unsigned", "退款编号"}, {"order_id", "bigint unsigned", "订单编号"},
			{"amount", "decimal(12,2)", "退款金额（元）"}, {"reason", "varchar(100)", "退款原因"},
		},
	}
	report := tableData{
		db: "reports", name: "daily_sales", label: "历史销售日报",
		columns: []column{{"trade_date", "date", "统计日期"}, {"orders", "int", "订单量"}, {"sales", "decimal(14,2)", "销售额（元）"}},
	}
	for i := range 7 {
		report.rows = append(report.rows, []string{start.AddDate(0, 0, -i-7).Format(time.DateOnly), strconv.Itoa(235 + 13*i), fmt.Sprintf("%d.00", 80600+i*1583)})
	}
	return []tableData{orders, customers, products, refunds, report}
}
