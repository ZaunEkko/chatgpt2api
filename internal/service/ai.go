package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/protocol"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	chatgpt "github.com/ZaunEkko/chatgpt2api/internal/upstream"
	"github.com/disintegration/imaging"
)

type AIService struct {
	gate        imageGate
	codexLimits imageCooldowns
	accounts    *AccountService
	catalog     *CatalogService
	images      *ImageService
	logs        *LogService
	proxy       *ProxyService
	config      *config.Config
	cacheMu     sync.Mutex
	cache       map[string]cachedProtocol
}
type cachedProtocol struct {
	Value     json.RawMessage
	ExpiresAt time.Time
}

type ImageRequest struct {
	Studio         *repository.StudioTurn
	ticket         *imageTicket
	Prompt         string
	Prompts        []string
	Model          string
	Count          int
	Size           string
	Quality        string
	ResponseFormat string
	Options        chatgpt.ImageOptions
	// AutoModel records that the caller left the model to the service, so it
	// may pick another image model when the requested output needs one.
	AutoModel bool
	// OnPartial streams previews: index is the image position in the batch.
	OnPartial  func(index int, partialIndex int, data []byte)
	BaseURL    string
	Stream     bool
	HistoryID  *int64
	TurnID     *int64
	Images     [][]byte
	ImageNames []string
	ImageMIMEs []string
	Masks      [][]byte
	MaskNames  []string
	MaskMIMEs  []string
}
type ImageResult struct {
	Index         int
	UpstreamModel string
	UpstreamSize  string
	AssetID       string
	B64           string
	URL           string
	RevisedPrompt string
	// Format, Width and Height describe the bytes actually returned,
	// which can differ from the request on the web route.
	Format string
	Width  int
	Height int
}
type ImageError struct {
	Err            error
	RetryAfter     int
	Status         int
	Type           string
	Code           string
	Param          any
	ConversationID string
	AccountEmail   string
}

func (e *ImageError) Error() string { return e.Err.Error() }

func NewAIService(accounts *AccountService, catalog *CatalogService, images *ImageService, logs *LogService, proxy *ProxyService, config *config.Config) *AIService {
	return &AIService{accounts: accounts, catalog: catalog, images: images, logs: logs, proxy: proxy, config: config, cache: map[string]cachedProtocol{}}
}

func (s *AIService) Text(ctx context.Context, modelName string, messages []map[string]any, effort string, search bool, delta func(string) error, callLog *CallLog) (string, error) {
	if modelName == "" {
		modelName = s.config.DefaultModel
	}
	callLog.Update(map[string]any{"model": modelName})
	backendModel := modelName
	if search && callLog.identity.Role == "admin" {
		backendModel = s.config.DefaultModel
	}
	output := strings.Builder{}
	var err error
	var eligible []int64
	var requests map[int64]string
	if backendModel != "auto" {
		requests, err = s.catalog.textAccounts(ctx, callLog.identity, backendModel)
		if err != nil {
			return "", err
		}
		for accountID := range requests {
			eligible = append(eligible, accountID)
		}
	}
	attempted, conversationID, email := map[string]bool{}, "", ""
	for {
		token, tokenErr := s.accounts.textToken(ctx, attempted, callLog.identity.PlanFilter(), backendModel, eligible)
		if tokenErr != nil {
			err = tokenErr
			break
		}
		attempted[token] = true
		account, accountErr := s.accounts.Account(ctx, token)
		if accountErr != nil {
			err = accountErr
			break
		}
		email = ""
		if account.Email != nil {
			email = *account.Email
		}
		callLog.Update(map[string]any{"account_email": email})
		callLog.Add("已选择上游账号", map[string]any{"account_email": email})
		client := chatgpt.NewOpenAIBackendAPI(token, account.Proxy, s.proxy, s.config).WithAccountID(account.AccountID)
		requestID := backendModel
		if requests != nil {
			requestID = requests[account.ID]
			if requestID == "" {
				return "", ErrModelDenied
			}
		}
		emitted := false
		callLog.Add("开始准备上游请求", map[string]any{"model": backendModel, "thinking_effort": effort, "search": search})
		raw, clean := "", ""
		emit := func(value string) error {
			emitted = true
			if search {
				raw += value
				next := protocol.CleanSearchText(raw)
				if !strings.HasPrefix(next, clean) {
					return nil
				}
				value = strings.TrimPrefix(next, clean)
				clean = next
				if value == "" {
					return nil
				}
			}
			output.WriteString(value)
			if delta != nil {
				return delta(value)
			}
			return nil
		}
		conversationID, err = client.StartConversation(ctx, messages, requestID, effort, nil, search, emit)
		// Only a confirmed empty terminal completion may fall back. Never
		// replay an ambiguous timeout, a tool call or a partial text stream.
		if errors.Is(err, chatgpt.ErrEmptyCompletion) && !emitted && !search && effort == "" && s.config.ThinkingEffort == "max" && ctx.Err() == nil {
			callLog.Add("最大思考未返回正文，改用自动思考重试一次", nil)
			if s.config.Account.RemoveConversation && conversationID != "" {
				client.DeleteConversation(ctx, conversationID)
			}
			client = chatgpt.NewOpenAIBackendAPI(token, account.Proxy, s.proxy, s.config).WithAccountID(account.AccountID)
			conversationID, err = client.StartConversation(ctx, messages, requestID, "auto", nil, false, emit)
		}
		if err == nil {
			s.accounts.MarkTextUsed(ctx, token)
			if s.config.Account.RemoveConversation && conversationID != "" {
				client.DeleteConversation(context.Background(), conversationID)
			}
			break
		}
		s.accounts.RecordTextError(ctx, token, err)
		callLog.Add("上游调用失败", map[string]any{"error": err.Error(), "response_started": emitted})
		if emitted || !invalidTokenError(err) {
			break
		}
		refreshed, refreshErr := s.accounts.RefreshToken(ctx, token, true)
		if refreshErr == nil && refreshed != "" && refreshed != token && !attempted[refreshed] {
			continue
		}
		s.accounts.RemoveInvalid(ctx, token)
	}
	if err == nil && strings.TrimSpace(output.String()) == "" {
		err = errors.New("模型没有返回正文，请重新发送。")
	}
	if err == nil {
		callLog.Update(map[string]any{"conversation_id": conversationID})
		callLog.Add("上游 SSE 已完成", map[string]any{"conversation_id": conversationID, "output_chars": output.Len()})
	}
	if err != nil {
		callLog.Save("调用失败", "failed", map[string]any{"error": err.Error(), "account_email": email, "conversation_id": conversationID})
	} else {
		callLog.Save("调用完成", "success", map[string]any{"account_email": email, "conversation_id": conversationID})
	}
	return output.String(), err
}

func (s *AIService) PrepareMessages(messages []map[string]any) []map[string]any {
	if s.config.SystemPrompt != "" {
		messages = append([]map[string]any{{"role": "system", "content": s.config.SystemPrompt}}, messages...)
	}
	if !s.config.Cache.NormalizeMessages {
		return messages
	}
	result := make([]map[string]any, 0, len(messages))
	previous := ""
	for _, message := range messages {
		if s.config.Cache.DropAssistantHistory && message["role"] == "assistant" {
			continue
		}
		data, _ := json.Marshal(message)
		signature := string(data)
		if s.config.Cache.DropAdjacentDuplicates && signature == previous {
			continue
		}
		result = append(result, message)
		previous = signature
	}
	return result
}

// ProtocolCacheKey 按接口协议分区缓存：/v1/chat/completions 与 /v1/responses
// 归一化后的 messages 可能完全相同，key 里必须带协议，否则会互相命中对方的响应格式。
func (s *AIService) ProtocolCacheKey(protocol string, body map[string]any, messages []map[string]any, stream bool) string {
	keys := []string{"frequency_penalty", "max_completion_tokens", "max_tokens", "metadata", "model", "presence_penalty", "reasoning_effort", "response_format", "seed", "stop", "stream_options", "temperature", "thinking_effort", "tool_choice", "tools", "top_p", "user", "reasoning"}
	payload := map[string]any{"protocol": protocol, "messages": messages, "stream": stream}
	for _, key := range keys {
		if value, ok := body[key]; ok {
			payload[key] = value
		}
	}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *AIService) CachedProtocol(key string, stream bool, target any) bool {
	if !s.config.Cache.Enabled || s.config.Cache.TTLSeconds <= 0 || stream && !s.config.Cache.StreamCache {
		return false
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	item, ok := s.cache[key]
	if !ok || time.Now().After(item.ExpiresAt) {
		delete(s.cache, key)
		return false
	}
	return json.Unmarshal(item.Value, target) == nil
}

func (s *AIService) StoreProtocol(key string, stream bool, value any) {
	if !s.config.Cache.Enabled || s.config.Cache.TTLSeconds <= 0 || stream && !s.config.Cache.StreamCache {
		return
	}
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	now := time.Now()
	for current, item := range s.cache {
		if now.After(item.ExpiresAt) {
			delete(s.cache, current)
		}
	}
	for len(s.cache) >= max(1, s.config.Cache.MaxEntries) {
		oldest := ""
		for current, item := range s.cache {
			if oldest == "" || item.ExpiresAt.Before(s.cache[oldest].ExpiresAt) {
				oldest = current
			}
		}
		delete(s.cache, oldest)
	}
	s.cache[key] = cachedProtocol{Value: data, ExpiresAt: now.Add(time.Duration(s.config.Cache.TTLSeconds) * time.Second)}
}

// generateImage 选一个账号生成一张图；retryable 表示换号重试可能成功（内容违规和没有可用额度不会重试）。
func (s *AIService) generateImage(ctx context.Context, request ImageRequest, callLog *CallLog, index int) (ImageResult, bool, error) {
	routes, plans := callLog.identity.ImageScope(request.Model)
	eligible, err := s.catalog.imageAccounts(ctx, callLog.identity, request.Model)
	if err != nil {
		return ImageResult{}, false, err
	}
	if !slices.Contains(routes, "web") {
		if limited := s.codexLimits.exclude(eligible, time.Now()); limited != nil {
			return ImageResult{}, false, limited
		}
	}
	token, err := s.accounts.imageToken(ctx, routes, plans, eligible)
	if err != nil {
		return ImageResult{}, false, newImageError(err)
	}
	success := false
	defer func() { s.accounts.ReleaseImageToken(context.Background(), token, success) }()
	account, err := s.accounts.Account(ctx, token)
	if err != nil {
		return ImageResult{}, false, err
	}
	controller, ok := eligible[account.ID]
	if !ok {
		return ImageResult{}, false, ErrModelDenied
	}
	codex := account.IsCodex && slices.Contains(routes, "codex") && slices.Contains(paidPlans, account.Type)
	name, _, requestedRoute := imageAlias(request.Model)
	webModel, toolModel := controller, name
	if requestedRoute == "web" && name != "gpt-image-2" {
		webModel = name
	}
	email := ""
	if account.Email != nil {
		email = *account.Email
	}
	callLog.Update(map[string]any{"account_email": email})
	callLog.Add("已选择上游账号", map[string]any{"account_email": email, "position": index})
	var data []byte
	var reportedModel, reportedSize string
	conversationID := ""
	if codex {
		options := request.Options
		// Codex takes a real mask; only the web route needs the alpha composite.
		if len(request.Masks) > 0 && len(request.Images) > 0 {
			options.Mask = request.Masks[0]
		}
		if request.OnPartial != nil && options.PartialImages > 0 {
			options.OnPartial = func(partial int, preview []byte) { request.OnPartial(index, partial, preview) }
		} else {
			options.PartialImages = 0
		}
		encoded := make([]string, 0, len(request.Images))
		for _, image := range request.Images {
			encoded = append(encoded, base64.StdEncoding.EncodeToString(image))
		}
		callLog.Add("请求 Codex 图片生成", map[string]any{"position": index})
		var image *chatgpt.CodexImage
		image, err = chatgpt.NewCodexAPI(token, chatgpt.CodexBaseURL, account.Proxy, s.proxy).WithAccountID(account.AccountID).StartImageGen(ctx, request.Prompt, controller, toolModel, encoded, defaultString(request.Size, "2048x2048"), defaultString(request.Quality, "auto"), options)
		if err == nil {
			data, reportedModel, reportedSize = image.Data, image.Model, image.Size
			callLog.Add("Codex 图片生成完成", map[string]any{"position": index, "requested_model": toolModel, "upstream_model": reportedModel, "upstream_size": reportedSize})
		}
	} else {
		client := chatgpt.NewOpenAIBackendAPI(token, account.Proxy, s.proxy, s.config).WithAccountID(account.AccountID)
		callLog.Add("请求上游对话", map[string]any{"position": index, "model": webModel})
		if request.Options.Format == "gif" || request.Options.Background == "transparent" {
			// The web route cannot animate or cut out a background; say so
			// instead of pretending, and report the real format below.
			callLog.Add("网页线路无法生成 GIF 或透明背景，按上游原图返回", map[string]any{"position": index, "output_format": request.Options.Format, "background": request.Options.Background})
		}
		content := []any{map[string]any{"type": "text", "text": imagePrompt(request.Prompt, request.Size, request.Quality)}}
		for imageIndex, image := range applyMasks(request.Images, request.Masks) {
			content = append(content, map[string]any{"type": "image", "data": image, "name": imageValue(request.ImageNames, imageIndex, "image.png"), "mime": imageValue(request.ImageMIMEs, imageIndex, "image/png")})
		}
		message := map[string]any{"role": "user", "content": content}
		if settings := imageGenerationSettings(request.Size); settings != nil {
			message["image_generation_settings"] = settings
		}
		policyText := strings.Builder{}
		conversationID, err = client.StartConversation(ctx, []map[string]any{message}, webModel, "", []string{"picture_v2"}, false, func(value string) error {
			policyText.WriteString(value)
			return nil
		})
		if err == nil && policyText.Len() > 0 {
			// 生成图片后助手也会附带说明文字，只有会话里没有图片时才视为拒绝
			var ids []string
			if ids, err = client.ImageIDs(ctx, conversationID); err == nil && len(ids) == 0 {
				err = &ImageError{Err: errors.New(policyText.String()), Status: 400, Type: "invalid_request_error", Code: "content_policy_violation"}
			}
		}
		if err == nil {
			callLog.Update(map[string]any{"conversation_id": conversationID})
			callLog.Add("上游对话已结束", map[string]any{"conversation_id": conversationID, "position": index})
			callLog.Add("开始轮询上游图片", map[string]any{"conversation_id": conversationID, "position": index})
			var ids []string
			ids, err = client.PollImages(ctx, conversationID)
			if err == nil {
				callLog.Add("获取到上游图片", map[string]any{"conversation_id": conversationID, "image_ids": ids, "position": index})
				data, err = client.Download(ctx, conversationID, ids[0])
			}
		}
	}
	if err != nil {
		imageErr := newImageError(err)
		if codex && imageErr.Code == "upstream_rate_limit" {
			s.codexLimits.mark(account.ID, time.Now().Add(time.Duration(imageErr.RetryAfter)*time.Second))
		}
		imageErr.ConversationID, imageErr.AccountEmail = conversationID, email
		return ImageResult{}, imageRetryable(imageErr), imageErr
	}
	if converted, ok := conformImageFormat(data, request.Options); ok {
		callLog.Add("上游未按要求的格式返回，已在本地转码", map[string]any{"position": index, "from": ImageFormat(data), "output_format": request.Options.Format})
		data = converted
	}
	stored, err := s.images.saveGenerated(ctx, data, request.BaseURL, callLog.identity, request.ticket.day)
	if err != nil {
		imageErr := newImageError(err)
		imageErr.ConversationID, imageErr.AccountEmail = conversationID, email
		// Regenerating the image cannot fix a storage failure.
		return ImageResult{}, false, imageErr
	}
	width, height := imagePixels(data)
	result := ImageResult{Index: index, B64: base64.StdEncoding.EncodeToString(data), URL: stored.URL, AssetID: stored.AssetID, RevisedPrompt: request.Prompt, UpstreamModel: reportedModel, UpstreamSize: reportedSize, Format: ImageFormat(data), Width: width, Height: height}
	callLog.Add("图片已保存", map[string]any{"position": index, "asset_id": stored.AssetID})
	success = true
	return result, false, nil
}

func (s *AIService) Images(ctx context.Context, request ImageRequest, callLog *CallLog) (out []ImageResult, failure error) {
	defer func() {
		if request.ticket != nil {
			s.settle(request.ticket, len(out))
		}
		if failure != nil {
			callLog.Save("调用失败", "failed", map[string]any{"error": failure.Error()})
		}
	}()
	if request.Model == "" || request.Model == "auto" {
		request.AutoModel = true
		var err error
		request.Model, err = s.ResolveModel(ctx, callLog.identity, request.Model, true)
		if err != nil {
			return nil, err
		}
	}
	// Only the native variants animate. Never override a model the caller named.
	if request.AutoModel && request.Options.Format == "gif" && !chatgpt.IsNativeImageVariant(request.Model) {
		if native := s.gifModel(ctx, callLog.identity); native != "" {
			callLog.Add("GIF 需要原生图片接口，已改用 "+native, map[string]any{"from": request.Model, "model": native})
			callLog.Update(map[string]any{"model": native})
			request.Model = native
		}
	}
	if !callLog.identity.Permits(request.Model) || slices.Contains(s.config.DisabledModels, CanonicalModel(request.Model)) {
		return nil, ErrModelDenied
	}
	if !s.IsImageModel(request.Model) {
		err := newImageError(errors.New("不支持此生图模型，请刷新模型列表"))
		callLog.Save("调用失败", "failed", map[string]any{"error": err.Error()})
		return nil, err
	}
	if err := request.ValidatePrompts(); err != nil {
		callLog.Save("调用失败", "failed", map[string]any{"error": err.Error()})
		return nil, err
	}
	if s.config.BaseURL != "" {
		request.BaseURL = s.config.BaseURL
	}
	if request.ticket == nil {
		var err error
		request.ticket, err = s.reserve(ctx, callLog.identity, request.Count)
		if err != nil {
			return nil, err
		}
	}
	slots := make(chan struct{}, request.ticket.slots)
	results := make([]ImageResult, request.Count)
	errs := make(chan error, request.Count)
	var wait sync.WaitGroup
	for index := range request.Count {
		slots <- struct{}{}
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			defer func() { <-slots }()
			single := request
			single.Prompt, single.Prompts = request.PromptFor(index), nil
			if ctx.Err() != nil {
				errs <- ctx.Err()
				return
			}
			for attempt := 0; ; attempt++ {
				result, retryable, err := s.generateImage(ctx, single, callLog, index)
				if err == nil {
					results[index] = result
					return
				}
				if !retryable || attempt >= s.config.Image.AccountRetries || ctx.Err() != nil {
					callLog.Add("单张生成失败", map[string]any{"position": index, "error": err.Error()})
					errs <- err
					return
				}
				callLog.Add("更换账号重试", map[string]any{"position": index, "attempt": attempt + 1, "error": err.Error()})
			}
		}(index)
	}
	wait.Wait()
	close(errs)
	results = slices.DeleteFunc(results, func(result ImageResult) bool { return result.AssetID == "" })
	if err := <-errs; err != nil && len(results) == 0 {
		detail := map[string]any{"error": err.Error()}
		var imageErr *ImageError
		if errors.As(err, &imageErr) {
			detail["account_email"], detail["conversation_id"] = imageErr.AccountEmail, imageErr.ConversationID
		}
		callLog.Save("调用失败", "failed", detail)
		return nil, err
	}
	urls := make([]string, 0, len(results))
	for _, result := range results {
		urls = append(urls, "/assets/"+result.AssetID)
	}
	detail := map[string]any{"urls": urls, "requested": request.Count, "completed": len(results)}
	if len(results) < request.Count {
		callLog.Save("部分成功", "partial", detail)
	} else {
		callLog.Save("调用完成", "success", detail)
	}
	return results, nil
}

// gifModel picks the newest native image variant this identity may call,
// since only those return animated GIF.
func (s *AIService) gifModel(ctx context.Context, id Identity) string {
	ids, err := s.catalog.Visible(ctx, id, false)
	if err != nil {
		return ""
	}
	variants := chatgpt.NativeImageVariants()
	// The list runs oldest first in flare, sunburst pairs: newest version first.
	for i := len(variants) - 2; i >= 0; i -= 2 {
		for _, candidate := range variants[i : i+2] {
			if slices.Contains(ids, candidate) && id.Permits(candidate) && !slices.Contains(s.config.DisabledModels, CanonicalModel(candidate)) {
				return candidate
			}
		}
	}
	return ""
}

func (s *AIService) IsImageModel(model string) bool {
	return IsImageModel(model)
}

func newImageError(err error) *ImageError {
	var imageErr *ImageError
	if errors.As(err, &imageErr) {
		return imageErr
	}
	// 上游 prepare 接口对会话准备参数返回 400/422 时与账号无关，换号重试没有意义。
	var upstreamErr *chatgpt.UpstreamHTTPError
	if errors.Is(err, chatgpt.ErrImageModelMismatch) {
		return &ImageError{Err: err, Status: http.StatusUnprocessableEntity, Type: "invalid_request_error", Code: "image_model_mismatch"}
	}
	if errors.As(err, &upstreamErr) && upstreamErr.StatusCode == http.StatusTooManyRequests {
		return upstreamImageLimit(imageRetryDelay(upstreamErr, time.Now()))
	}
	if errors.As(err, &upstreamErr) && upstreamErr.Context == "/backend-api/f/conversation/prepare" && (upstreamErr.StatusCode == http.StatusBadRequest || upstreamErr.StatusCode == http.StatusUnprocessableEntity) {
		return &ImageError{Err: err, Status: http.StatusUnprocessableEntity, Type: "invalid_request_error", Code: "upstream_prepare_rejected"}
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "图片额度") || strings.Contains(message, "no available") && strings.Contains(message, "image quota") {
		return &ImageError{Err: errors.New("no available image quota"), Status: 429, Type: "insufficient_quota", Code: "insufficient_quota"}
	}
	if strings.Contains(message, "content policy") || strings.Contains(message, "content_policy") || strings.Contains(message, "safety policy") {
		return &ImageError{Err: err, Status: 400, Type: "invalid_request_error", Code: "content_policy_violation"}
	}
	if errors.As(err, &upstreamErr) {
		if rejected := upstreamRequestError(upstreamErr); rejected != nil {
			return rejected
		}
	}
	// 503 rather than 502: Cloudflare replaces an origin 502 body with its own
	// error page, which would hide this message from API clients.
	return &ImageError{Err: err, Status: http.StatusServiceUnavailable, Type: "server_error", Code: "upstream_error"}
}

// upstreamRequestError turns an upstream 400/422 that blames the request
// itself (an unsupported option, a bad value) into a 400 carrying the
// upstream message, so the caller can fix the request instead of retrying.
func upstreamRequestError(err *chatgpt.UpstreamHTTPError) *ImageError {
	if err.StatusCode != http.StatusBadRequest && err.StatusCode != http.StatusUnprocessableEntity {
		return nil
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    any    `json:"code"`
			Param   any    `json:"param"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(err.Body), &body) != nil || strings.TrimSpace(body.Error.Message) == "" {
		return nil
	}
	kind := strings.ToLower(body.Error.Type)
	code, _ := body.Error.Code.(string)
	switch {
	case strings.Contains(kind, "user_error"), kind == "invalid_request_error":
	case code == "invalid_value", code == "unsupported_value", code == "unknown_parameter", code == "invalid_parameter":
	default:
		return nil
	}
	if code == "" {
		code = "invalid_request"
	}
	return &ImageError{Err: errors.New(body.Error.Message), Status: http.StatusBadRequest, Type: "invalid_request_error", Code: code, Param: body.Error.Param}
}

// imageRetryable 判断换账号重试是否有意义：内容违规和上游准备参数被拒绝都与账号无关。
func imageRetryable(err *ImageError) bool {
	// Another account cannot fix a request the upstream rejected as invalid.
	return err.Status != http.StatusBadRequest && err.Code != "content_policy_violation" && err.Code != "upstream_prepare_rejected" && err.Code != "image_model_mismatch"
}

func imageValue(values []string, index int, fallback string) string {
	if index < len(values) && values[index] != "" {
		return values[index]
	}
	return fallback
}

func applyMasks(images [][]byte, masks [][]byte) [][]byte {
	if len(masks) == 0 {
		return images
	}
	result := make([][]byte, 0, len(images))
	for index, data := range images {
		source, err := imaging.Decode(bytes.NewReader(data))
		if err != nil {
			result = append(result, data)
			continue
		}
		maskData := masks[min(index, len(masks)-1)]
		mask, err := imaging.Decode(bytes.NewReader(maskData))
		if err != nil {
			result = append(result, data)
			continue
		}
		bounds := source.Bounds()
		resized := imaging.Resize(mask, bounds.Dx(), bounds.Dy(), imaging.Lanczos)
		alpha := image.NewAlpha(bounds)
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				alpha.SetAlpha(x, y, color.Alpha{A: color.GrayModel.Convert(resized.At(x, y)).(color.Gray).Y})
			}
		}
		output := image.NewNRGBA(bounds)
		draw.DrawMask(output, bounds, source, bounds.Min, alpha, bounds.Min, draw.Src)
		buffer := bytes.NewBuffer(nil)
		if png.Encode(buffer, output) == nil {
			result = append(result, buffer.Bytes())
		} else {
			result = append(result, data)
		}
	}
	return result
}

// imagePrompt 现在只把质量提示写进正文；尺寸改由 message.metadata.image_generation_settings
// 的 aspect_ratio 表达，避免把 "2048x2048" 这类客户端参数直接塞给模型。
func imagePrompt(prompt string, size string, quality string) string {
	hints := []string{}
	if quality != "" && quality != "auto" {
		hints = append(hints, "输出图片质量为 "+quality+"。")
	}
	if len(hints) == 0 {
		return prompt
	}
	return prompt + "\n\n" + strings.Join(hints, "")
}

// imageGenerationSettings 把尺寸换算成网页端支持的宽高比枚举。
func imageGenerationSettings(size string) map[string]any {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(size)), "x")
	if len(parts) != 2 {
		return nil
	}
	width, widthErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, heightErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return nil
	}
	ratio := float64(width) / float64(height)
	options := []struct {
		label string
		value float64
	}{{"1:1", 1}, {"4:3", 4.0 / 3}, {"3:4", 3.0 / 4}, {"16:9", 16.0 / 9}, {"9:16", 9.0 / 16}}
	best, bestDiff := "", math.MaxFloat64
	for _, option := range options {
		diff := math.Abs(math.Log(ratio / option.value))
		if diff < bestDiff {
			best, bestDiff = option.label, diff
		}
	}
	return map[string]any{"aspect_ratio": best, "image_count": 1}
}
func defaultString(value string, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
func NewID(prefix string) string {
	return prefix + strings.ReplaceAll(fmt.Sprint(time.Now().UnixNano()), "-", "")
}
