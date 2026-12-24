package service

import (
	"context"
	"errors"
	"log"
	"strconv"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

const maxActiveTasks = 10

var ErrTooManyTasks = errors.New("进行中的任务太多了，请等一部分完成后再提交")

type TaskService struct {
	repo   *repository.Repository
	ai     *AIService
	config *config.Config
}

func NewTaskService(repo *repository.Repository, ai *AIService, config *config.Config) *TaskService {
	return &TaskService{repo: repo, ai: ai, config: config}
}

func (s *TaskService) List(ctx context.Context, ownerID string, ids []int64, types []string) ([]repository.Task, []int64, error) {
	if err := s.CleanupExpired(ctx); err != nil {
		return nil, nil, err
	}
	items, err := s.repo.Tasks(ctx, ownerID, ids, types)
	if err != nil {
		return nil, nil, err
	}
	found := map[int64]bool{}
	for _, item := range items {
		found[item.ID] = true
	}
	missing := []int64{}
	for _, id := range ids {
		if !found[id] {
			missing = append(missing, id)
		}
	}
	return items, missing, nil
}

func (s *TaskService) ResolveModel(ctx context.Context, id Identity, name string, image bool) (string, error) {
	return s.ai.ResolveModel(ctx, id, name, image)
}

func (s *TaskService) StartImageLog(identity Identity, endpoint, kind string) *CallLog {
	return s.ai.logs.NewCallLog(identity, endpoint, "", kind+" ", "", time.Now())
}

func (s *TaskService) SubmitImage(ctx context.Context, identity Identity, request ImageRequest, historyID *int64, turnID *int64, kind string, callLog *CallLog) (_ repository.Task, failure error) {
	callLog.SetRequest(request.Model, request.DisplayPrompt())
	defer func() {
		if failure != nil {
			callLog.Save("提交失败", "failed", map[string]any{"error": failure.Error()})
		}
	}()
	if err := request.ValidatePrompts(); err != nil {
		return repository.Task{}, err
	}
	model, err := s.ai.ResolveModel(ctx, identity, request.Model, true)
	if err != nil {
		return repository.Task{}, err
	}
	request.Model = model
	if request.Studio != nil && request.Studio.Image != nil {
		request.Studio.Image["model"] = model
	}
	callLog.Update(map[string]any{"model": model})
	active, err := s.repo.CountActiveTasks(ctx, identity.ID)
	if err != nil {
		return repository.Task{}, err
	}
	if active >= maxActiveTasks {
		return repository.Task{}, ErrTooManyTasks
	}
	if s.config.BaseURL != "" {
		request.BaseURL = s.config.BaseURL
	}
	request.ticket, err = s.ai.reserve(ctx, identity, request.Count)
	if err != nil {
		return repository.Task{}, err
	}
	queued := false
	defer func() {
		if !queued {
			s.ai.settle(request.ticket, 0)
		}
	}()
	prompt := request.DisplayPrompt()
	taskTitle := title(prompt)
	if historyID != nil && request.Studio == nil {
		if history, err := s.repo.Task(ctx, identity.ID, *historyID); err == nil {
			taskTitle = history.Title
		}
	}
	now := time.Now().UTC()
	item := repository.Task{OwnerID: identity.ID, HistoryID: historyID, TurnID: turnID, Title: taskTitle, Type: kind, Status: "queued", Prompt: prompt, Model: request.Model, Size: request.Size, Quality: request.Quality, OutputCount: request.Count, BaseURL: request.BaseURL, CreatedAt: now, UpdatedAt: now}
	item, err = s.repo.EnqueueStudioTask(ctx, item, request.Studio)
	if err == nil {
		queued = true
		go s.runImage(identity, item, request, callLog)
	}
	return item, err
}

func (s *TaskService) runImage(identity Identity, task repository.Task, request ImageRequest, callLog *CallLog) {
	defer callLog.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	task.Status, task.Progress, task.StartedAt, task.UpdatedAt = "running", "", &now, now
	if _, err := s.repo.SaveTask(ctx, task); err != nil {
		s.ai.settle(request.ticket, 0)
		log.Printf("start image task %d: %T", task.ID, err)
		s.failTask(ctx, task, "任务未能启动，请稍后重试")
		return
	}
	started := time.Now()
	var results []ImageResult
	var err error
	if identity.Role != "admin" {
		current, lookupErr := s.repo.APIKeyByID(ctx, identity.ID)
		if lookupErr != nil || !current.Enabled || !KeyIdentity(current).Permits(request.Model) {
			err = ErrModelDenied
		} else {
			callLog.identity = KeyIdentity(current)
		}
	}
	if err == nil {
		results, err = s.ai.Images(ctx, request, callLog)
	} else {
		s.ai.settle(request.ticket, 0)
		callLog.Save("调用失败", "failed", map[string]any{"error": err.Error()})
	}
	ended := time.Now().UTC()
	duration := int(time.Since(started).Milliseconds())
	task.EndedAt, task.UpdatedAt, task.DurationMS = &ended, ended, &duration
	if err != nil {
		var imageErr *ImageError
		if errors.As(err, &imageErr) {
			task.ConversationID = imageErr.ConversationID
			task.AccountEmail = imageErr.AccountEmail
		}
		s.failTask(ctx, task, err.Error())
		return
	}
	s.finishImage(ctx, task, request, results)
}

func (s *TaskService) finishImage(ctx context.Context, task repository.Task, request ImageRequest, results []ImageResult) {
	output := make([]repository.TaskResult, 0, len(results))
	for _, result := range results {
		ext, contentType := imageFileType(result.Format)
		output = append(output, repository.TaskResult{TaskID: task.ID, Position: result.Index, Type: "image", Name: "image-" + strconv.Itoa(result.Index+1) + ext, URL: "/assets/" + result.AssetID, RevisedPrompt: result.RevisedPrompt, ContentType: contentType})
	}
	task.InputTokens, task.OutputTokens, task.TotalTokens = imageTaskUsage(request, results)
	task.Status, task.Progress = "success", ""
	if len(results) < request.Count {
		task.Status = "partial"
		task.Error = "部分图片生成失败"
	}
	// Retry only the database transaction, never the paid generation.
	if err := persistTask(func() error { return s.repo.CompleteTask(ctx, task, output) }); err != nil {
		log.Printf("save image results for task %d: %T", task.ID, err)
		s.failTask(ctx, task, "图片结果未能写入记录，请先联系管理员核对图库，避免重复生成")
		return
	}
	s.repo.RememberModel(ctx, task.OwnerID, "image", task.Model)
}

func (s *TaskService) failTask(ctx context.Context, task repository.Task, message string) {
	now := time.Now().UTC()
	task.Status, task.Error, task.Progress = "error", message, ""
	task.UpdatedAt, task.EndedAt = now, &now
	if err := persistTask(func() error {
		return s.repo.FailTask(ctx, task)
	}); err != nil {
		log.Printf("save failed image task %d: %T", task.ID, err)
	}
}

func persistTask(write func() error) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 100 * time.Millisecond)
		}
		err = write()
		if err == nil || errors.Is(err, repository.ErrNotFound) {
			break
		}
	}
	return err
}

func (s *TaskService) CleanupExpired(ctx context.Context) error {
	days := s.config.RetentionDays()
	if days <= 0 {
		return nil
	}
	return s.repo.DeleteFinishedTasksBefore(ctx, time.Now().AddDate(0, 0, -days))
}
func title(value string) string {
	runes := []rune(value)
	if len(runes) > 24 {
		return string(runes[:24])
	}
	return value
}
