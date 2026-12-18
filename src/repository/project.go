package repository

import (
	"context"
	"database/sql"
	"time"
)

type Project struct {
	ID          uint64    `json:"id"`
	OwnerID     uint64    `json:"owner_id"`
	Name        string    `json:"name"`
	Description *string   `json:"description"`
	RepoURL     *string   `json:"repo_url"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type ProjectRepository struct {
	DB *sql.DB
}

const projectSelect = "SELECT id, owner_id, name, description, repo_url, created_at, updated_at FROM code_project WHERE owner_id = ?"

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.OwnerID, &p.Name, &p.Description, &p.RepoURL, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func (r ProjectRepository) List(ctx context.Context, ownerID uint64) ([]Project, error) {
	rows, err := r.DB.QueryContext(ctx, projectSelect+" ORDER BY id DESC", ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	projects := []Project{}
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, project)
	}
	return projects, rows.Err()
}

func (r ProjectRepository) Get(ctx context.Context, ownerID, id uint64) (Project, error) {
	return scanProject(r.DB.QueryRowContext(ctx, projectSelect+" AND id = ?", ownerID, id))
}

// 新建时 ID 为零。写入与回读在同一个事务中完成，避免并发修改影响响应。
func (r ProjectRepository) Save(ctx context.Context, p Project) (Project, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()

	if p.ID == 0 {
		result, err := tx.ExecContext(ctx,
			"INSERT INTO code_project (owner_id, name, description, repo_url) VALUES (?, ?, ?, ?)",
			p.OwnerID, p.Name, p.Description, p.RepoURL)
		if err != nil {
			return Project{}, err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return Project{}, err
		}
		p.ID = uint64(id)
	} else {
		_, err := tx.ExecContext(ctx,
			"UPDATE code_project SET name = ?, description = ?, repo_url = ? WHERE owner_id = ? AND id = ?",
			p.Name, p.Description, p.RepoURL, p.OwnerID, p.ID)
		if err != nil {
			return Project{}, err
		}
	}

	// 相同内容的更新也可能影响零行，通过回读区分它与项目不存在。
	saved, err := scanProject(tx.QueryRowContext(ctx, projectSelect+" AND id = ?", p.OwnerID, p.ID))
	if err != nil {
		return Project{}, err
	}
	return saved, tx.Commit()
}

func (r ProjectRepository) Delete(ctx context.Context, ownerID, id uint64) error {
	result, err := r.DB.ExecContext(ctx, "DELETE FROM code_project WHERE owner_id = ? AND id = ?", ownerID, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}
