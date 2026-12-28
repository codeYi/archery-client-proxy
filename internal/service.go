package desktop

import (
	"archery-desktop/internal/model"
	"context"
)

// service 把在线适配器与离线演示隔开。前端没有任意 HTTP、文件或数据库访问入口。
type service interface {
	Login(context.Context, string, string) (model.Session, error)
	Verify(context.Context, string) (model.Session, error)
	Refresh(context.Context) (model.Session, error)
	Logout(context.Context) error
	Instances(context.Context) ([]string, error)
	Resources(context.Context, string, string, string) ([]string, error)
	Describe(context.Context, string, string, string) (string, error)
	Query(context.Context, model.Query) (model.Result, error)
	Groups(context.Context) ([]string, error)
	GroupsForInstance(context.Context, string) (model.ApplicationGroups, error)
	GroupInstances(context.Context, string) ([]string, error)
	ChangeGroups(context.Context) ([]string, error)
	ChangeInstances(context.Context, string) ([]string, error)
	ChangeDatabases(context.Context, string, string) ([]string, error)
	ReviewChange(context.Context, model.Change) (model.ChangeReview, error)
	SubmitChange(context.Context, model.Change, model.ChangeReview) (string, error)
	WorkPage(context.Context, string, int, int) (model.WorkPage, error)
	WorkDetail(context.Context, string, int, string) (model.WorkDetail, error)
	ActOnWork(context.Context, string, model.WorkDetail, string, string) error
	Apply(context.Context, model.Application) (model.ApplicationReceipt, error)
	Applications(context.Context) ([]model.Grant, error)
	ApplicationProgress(context.Context, string) (model.ApplicationProgress, error)
	Privileges(context.Context) ([]model.Grant, error)
	QueryAccess(context.Context) (model.AccessSnapshot, error)
}
