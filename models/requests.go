package models

type ShareMirrorToUserRequest struct {
	TaskID          string `json:"task_id" binding:"omitempty,uuid"`
	TargetUserEmail string `json:"target_user_email" binding:"required,email"`
}

type GetAllMirrorsOrderBy string

const (
	OrderByCreatedAtUTC GetAllMirrorsOrderBy = "created_at_utc"
	OrderByUpdatedAtUTC GetAllMirrorsOrderBy = "updated_at_utc"
	OrderByStatus       GetAllMirrorsOrderBy = "status"
	OrderByPostDownload GetAllMirrorsOrderBy = "post_download_task"
	OrderByName         GetAllMirrorsOrderBy = "name"
	OrderBySize         GetAllMirrorsOrderBy = "size"
)

type GetAllMirrorsQueryParams struct {
	Status  string               `form:"status"`
	Page    uint                 `form:"page,default=1" binding:"gte=1"`
	Limit   uint                 `form:"limit,default=10" binding:"gte=1,lte=100"`
	OrderBy GetAllMirrorsOrderBy `form:"order_by,default=created_at_utc" binding:"oneof=created_at_utc updated_at_utc status post_download_task name size"`
	Order   string               `form:"order,default=desc" binding:"oneof=asc desc"`
}

type GetAllMirrorsResponse struct {
	Mirrors      []*Status `json:"mirrors"`
	TotalCount   uint      `json:"total_count"`
	CurrentPage  uint      `json:"current_page"`
	TotalPages   uint      `json:"total_pages"`
	ItemsPerPage uint      `json:"items_per_page"`
}
