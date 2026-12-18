package claude

import "fmt"

// ParseMessage parses a raw JSON message from CLI output into a typed Message.
// Returns nil for unrecognized message types (forward-compatible).
func ParseMessage(data map[string]any) (Message, error) {
	if data == nil {
		return nil, &MessageParseError{SDKError: SDKError{Message: "Invalid message data: nil"}}
	}

	msgType, _ := data["type"].(string)
	if msgType == "" {
		return nil, &MessageParseError{
			SDKError: SDKError{Message: "Message missing 'type' field"},
			Data:     data,
		}
	}

	switch msgType {
	case "user":
		return parseUserMessage(data)
	case "assistant":
		return parseAssistantMessage(data)
	case "system":
		return parseSystemMessage(data)
	case "result":
		return parseResultMessage(data)
	case "stream_event":
		return parseStreamEvent(data)
	case "rate_limit_event":
		return parseRateLimitEvent(data)
	case "tool_progress":
		return parseToolProgressMessage(data)
	case "tool_use_summary":
		return &ToolUseSummaryMessage{
			Summary:             stringField(data, "summary"),
			PrecedingToolUseIDs: stringSliceField(data, "preceding_tool_use_ids"),
			UUID:                stringField(data, "uuid"),
			SessionID:           stringField(data, "session_id"),
		}, nil
	case "conversation_reset":
		return parseConversationResetMessage(data)
	case "command_lifecycle":
		return parseCommandLifecycleMessage(SystemMessage{
			Subtype:   "command_lifecycle",
			Data:      data,
			Timestamp: stringField(data, "timestamp"),
		}, data), nil

	default:
		// Forward-compatible: skip unrecognized message types
		return nil, nil
	}
}

func parseUserMessage(data map[string]any) (*UserMessage, error) {
	msg := &UserMessage{
		ParentToolUseID: stringField(data, "parent_tool_use_id"),
		UUID:            stringField(data, "uuid"),
		Timestamp:       stringField(data, "timestamp"),
		IsMeta:          boolField(data, "isMeta"),
		IsReplay:        boolField(data, "isReplay"),
		Origin:          parseMessageOrigin(data),
		ToolResultMeta:  parseToolResultMeta(data),
		AgentID:         stringField(data, "agent_id"),
	}

	if tr, ok := data["tool_use_result"]; ok && tr != nil {
		msg.ToolUseResultValue = tr
		if m, ok := tr.(map[string]any); ok {
			msg.ToolUseResult = m
		}
	}

	rawMessage, exists := data["message"]
	if !exists || rawMessage == nil {
		return nil, &MessageParseError{
			SDKError: SDKError{Message: "Missing 'message' field in user message"},
			Data:     data,
		}
	}
	message, ok := rawMessage.(map[string]any)
	if !ok {
		return nil, &MessageParseError{
			SDKError: SDKError{Message: "Wrong type for 'message' field in user message"},
			Data:     data,
		}
	}

	parsedContent, err := parseMessageContentValue(message["content"])
	if err != nil {
		return nil, err
	}
	msg.Content = parsedContent

	if raw, ok := data["pasted_content"].([]any); ok {
		pasted := make([]any, 0, len(raw))
		for _, item := range raw {
			v, err := parseMessageContentValue(item)
			if err != nil {
				return nil, err
			}
			pasted = append(pasted, v)
		}
		msg.PastedContent = pasted
	}

	if raw, ok := data["inline_pastes"].([]any); ok {
		inline := make([]string, 0, len(raw))
		for _, item := range raw {
			if s, ok := item.(string); ok {
				inline = append(inline, s)
			}
		}
		msg.InlinePastes = inline
	}

	return msg, nil
}

// parseMessageContentValue parses a single MessageParam-shaped content
// value: a plain string, or a []ContentBlock for a structured array. Used
// for both UserMessage.Content and each element of UserMessage.PastedContent
// (TypeScript SDK v0.3.277's `pasted_content?: MessageParam['content'][]`).
func parseMessageContentValue(content any) (any, error) {
	switch c := content.(type) {
	case string:
		return c, nil
	case []any:
		return parseContentBlocks(c)
	default:
		return fmt.Sprintf("%v", content), nil
	}
}

func parseAssistantMessage(data map[string]any) (*AssistantMessage, error) {
	rawMessage, exists := data["message"]
	if !exists || rawMessage == nil {
		return nil, &MessageParseError{
			SDKError: SDKError{Message: "Missing 'message' field in assistant message"},
			Data:     data,
		}
	}
	message, ok := rawMessage.(map[string]any)
	if !ok {
		return nil, &MessageParseError{
			SDKError: SDKError{Message: "Wrong type for 'message' field in assistant message"},
			Data:     data,
		}
	}

	rawContent, hasContent := message["content"]
	if !hasContent || rawContent == nil {
		return nil, &MessageParseError{
			SDKError: SDKError{Message: "Missing 'content' field in assistant message"},
			Data:     data,
		}
	}
	contentRaw, ok := rawContent.([]any)
	if !ok {
		return nil, &MessageParseError{
			SDKError: SDKError{Message: fmt.Sprintf("Invalid assistant content: expected list, got %T", rawContent)},
			Data:     data,
		}
	}

	blocks, err := parseContentBlocks(contentRaw)
	if err != nil {
		return nil, err
	}

	model, _ := message["model"].(string)

	msg := &AssistantMessage{
		Content:          blocks,
		Model:            model,
		ParentToolUseID:  stringField(data, "parent_tool_use_id"),
		MessageID:        stringField(message, "id"),
		SessionID:        stringField(data, "session_id"),
		UUID:             stringField(data, "uuid"),
		StopReason:       stringField(message, "stop_reason"),
		Aborted:          boolField(message, "aborted"),
		RequestID:        stringField(data, "request_id"),
		Timestamp:        stringField(data, "timestamp"),
		UserMessageUUID:  stringField(data, "user_message_uuid"),
		UserMessageUUIDs: stringSliceField(data, "user_message_uuids"),
		ResumeReason:     stringField(data, "resume_reason"),
		AgentID:          stringField(data, "agent_id"),
	}

	if errStr := stringField(data, "error"); errStr != "" {
		msg.Error = AssistantMessageError(errStr)
	}

	if usage, ok := message["usage"].(map[string]any); ok {
		msg.Usage = usage
	}

	if sd, ok := message["stop_details"].(map[string]any); ok {
		msg.StopDetails = sd
	}

	if rawCU, ok := data["context_usage"].(map[string]any); ok {
		msg.ContextUsage = parseAssistantContextUsage(rawCU)
	} else if rawCU, ok := message["context_usage"].(map[string]any); ok {
		msg.ContextUsage = parseAssistantContextUsage(rawCU)
	}

	if rawUR, ok := data["usage_report"].(map[string]any); ok {
		msg.UsageReport = parseAssistantUsageReport(rawUR)
	} else if rawUR, ok := message["usage_report"].(map[string]any); ok {
		msg.UsageReport = parseAssistantUsageReport(rawUR)
	}

	if rawMeta, ok := data["tool_use_meta"].(map[string]any); ok {
		meta := make(ToolUseMeta, len(rawMeta))
		for id, v := range rawMeta {
			if entry, ok := v.(map[string]any); ok {
				meta[id] = ToolUseMetaEntry{
					Name:    stringField(entry, "name"),
					IconURL: stringField(entry, "icon_url"),
				}
			}
		}
		msg.ToolUseMeta = meta
	}

	msg.RawData = data

	return msg, nil
}

func parseSystemMessage(data map[string]any) (Message, error) {
	subtype := stringField(data, "subtype")
	if subtype == "" {
		return nil, &MessageParseError{
			SDKError: SDKError{Message: "Missing 'subtype' field in system message"},
			Data:     data,
		}
	}

	base := SystemMessage{
		Subtype:   subtype,
		Data:      data,
		Timestamp: stringField(data, "timestamp"),
	}

	switch subtype {
	case "task_started":
		return &TaskStartedMessage{
			SystemMessage:   base,
			TaskID:          stringField(data, "task_id"),
			Description:     stringField(data, "description"),
			UUID:            stringField(data, "uuid"),
			SessionID:       stringField(data, "session_id"),
			ToolUseID:       stringField(data, "tool_use_id"),
			TaskType:        stringField(data, "task_type"),
			SubagentType:    stringField(data, "subagent_type"),
			TaskDescription: stringField(data, "task_description"),
			IsBackgrounded:  optionalBoolField(data, "is_backgrounded"),
			SpawnDepth:      optionalIntField(data, "spawn_depth"),
			Ambient:         optionalBoolField(data, "ambient"),
			RunID:           stringField(data, "run_id"),
			ParentTaskID:    stringField(data, "parent_task_id"),
			WorkflowName:    stringField(data, "workflow_name"),
			Prompt:          stringField(data, "prompt"),
			SkipTranscript:  optionalBoolField(data, "skip_transcript"),
		}, nil

	case "task_progress":
		usage := parseTaskUsage(data["usage"])
		return &TaskProgressMessage{
			SystemMessage:   base,
			TaskID:          stringField(data, "task_id"),
			Description:     stringField(data, "description"),
			Usage:           usage,
			UUID:            stringField(data, "uuid"),
			SessionID:       stringField(data, "session_id"),
			ToolUseID:       stringField(data, "tool_use_id"),
			LastToolName:    stringField(data, "last_tool_name"),
			Summary:         stringField(data, "summary"),
			SubagentType:    stringField(data, "subagent_type"),
			TaskDescription: stringField(data, "task_description"),
			Blocked:         boolField(data, "blocked"),
			RunID:           stringField(data, "run_id"),
		}, nil

	case "mirror_error":
		msg := &MirrorErrorMessage{
			SystemMessage: base,
			Error:         stringField(data, "error"),
			UUID:          stringField(data, "uuid"),
			SessionID:     stringField(data, "session_id"),
		}
		if keyMap, ok := data["key"].(map[string]any); ok {
			msg.Key = &SessionKey{
				ProjectKey: stringField(keyMap, "project_key"),
				SessionID:  stringField(keyMap, "session_id"),
				Subpath:    stringField(keyMap, "subpath"),
			}
		}
		return msg, nil

	case "session_state_changed":
		return &SessionStateChangedMessage{
			SystemMessage: base,
			State:         SessionStateChangedState(stringField(data, "state")),
			UUID:          stringField(data, "uuid"),
			SessionID:     stringField(data, "session_id"),
		}, nil

	case "informational":
		return &InformationalMessage{
			SystemMessage:       base,
			Content:             stringField(data, "content"),
			Level:               InformationalLevel(stringField(data, "level")),
			ToolUseID:           stringField(data, "tool_use_id"),
			PreventContinuation: boolField(data, "prevent_continuation"),
			Tag:                 stringField(data, "tag"),
			UUID:                stringField(data, "uuid"),
			SessionID:           stringField(data, "session_id"),
		}, nil

	case "task_updated":
		msg := &TaskUpdatedMessage{
			SystemMessage: base,
			TaskID:        stringField(data, "task_id"),
			SessionID:     stringField(data, "session_id"),
			UUID:          stringField(data, "uuid"),
			RunID:         stringField(data, "run_id"),
		}
		if patch, ok := data["patch"].(map[string]any); ok {
			msg.Patch = patch
			if s, ok := patch["status"].(string); ok {
				msg.Status = TaskUpdatedStatus(s)
			}
		}
		return msg, nil

	case "command_lifecycle":
		return parseCommandLifecycleMessage(base, data), nil

	case "background_tasks_changed":
		msg := &BackgroundTasksChangedMessage{
			SystemMessage: base,
			SessionID:     stringField(data, "session_id"),
			UUID:          stringField(data, "uuid"),
		}
		if rawTasks, ok := data["tasks"].([]any); ok {
			msg.Tasks = make([]BackgroundTaskInfo, 0, len(rawTasks))
			for _, rawTask := range rawTasks {
				taskMap, ok := rawTask.(map[string]any)
				if !ok {
					continue
				}
				msg.Tasks = append(msg.Tasks, BackgroundTaskInfo{
					TaskID:       stringField(taskMap, "task_id"),
					TaskType:     stringField(taskMap, "task_type"),
					Description:  stringField(taskMap, "description"),
					Ambient:      optionalBoolField(taskMap, "ambient"),
					RunID:        stringField(taskMap, "run_id"),
					ParentTaskID: stringField(taskMap, "parent_task_id"),
					SubagentType: stringField(taskMap, "subagent_type"),
				})
			}
		}
		return msg, nil

	case "task_notification":
		var usage *TaskUsage
		if u := data["usage"]; u != nil {
			tu := parseTaskUsage(u)
			usage = &tu
		}
		return &TaskNotificationMessage{
			SystemMessage:   base,
			TaskID:          stringField(data, "task_id"),
			Status:          TaskNotificationStatus(stringField(data, "status")),
			Reason:          TaskNotificationReason(stringField(data, "reason")),
			TaskType:        stringField(data, "task_type"),
			OutputFile:      stringField(data, "output_file"),
			Summary:         stringField(data, "summary"),
			UUID:            stringField(data, "uuid"),
			SessionID:       stringField(data, "session_id"),
			ToolUseID:       stringField(data, "tool_use_id"),
			Usage:           usage,
			SubagentType:    stringField(data, "subagent_type"),
			TaskDescription: stringField(data, "task_description"),
			Ambient:         optionalBoolField(data, "ambient"),
			ResourceLinks:   parseMcpResourceLinks(data["resource_links"]),
			RunID:           stringField(data, "run_id"),
			DurationMs:      optionalIntField(data, "duration_ms"),
		}, nil

	case "api_retry":
		msg := &ApiRetryMessage{
			SystemMessage: base,
			AttemptNumber: intFieldOr(data, "attempt", "attempt_number"),
			MaxRetries:    intField(data, "max_retries"),
			MaxAttempts:   intField(data, "max_attempts"),
			DelayMs:       intFieldOr(data, "retry_delay_ms", "delay_ms"),
			ErrorMessage:  stringField(data, "error_message"),
		}
		if _, ok := data["max_attempts"]; !ok {
			if _, ok := data["max_retries"]; ok {
				msg.MaxAttempts = msg.MaxRetries + 1
			}
		}
		if v, ok := data["error_status"]; ok {
			if status := intFromAny(v); status != 0 {
				msg.ErrorStatus = &status
			}
		}
		if errStr, ok := data["error"].(string); ok {
			msg.Error = ApiRetryError(errStr)
		}
		if nr, ok := data["no_response"].(map[string]any); ok {
			msg.NoResponse = &ApiRetryNoResponse{
				WaitedMs:    intField(nr, "waited_ms"),
				RetryWaitMs: intField(nr, "retry_wait_ms"),
			}
		}
		if ul, ok := data["usage_limit"].(map[string]any); ok {
			msg.UsageLimit = &ApiRetryUsageLimit{
				RateLimitType: stringField(ul, "rate_limit_type"),
				ResetsAt:      int64FromAny(ul["resets_at"]),
			}
		}
		return msg, nil

	case "memory_recall":
		var paths []string
		if raw, ok := data["paths"].([]any); ok {
			paths = make([]string, 0, len(raw))
			for _, p := range raw {
				if s, ok := p.(string); ok {
					paths = append(paths, s)
				}
			}
		}
		return &MemoryRecallMessage{
			SystemMessage: base,
			Paths:         paths,
		}, nil

	case "elicitation_complete":
		var result map[string]any
		if r, ok := data["result"].(map[string]any); ok {
			result = r
		}
		return &ElicitationCompleteMessage{
			SystemMessage: base,
			RequestID:     stringField(data, "request_id"),
			ServerName:    stringField(data, "server_name"),
			Result:        result,
		}, nil

	case "hook_started", "hook_response":
		msg := &HookEventMessage{
			SystemMessage: base,
			HookEvent:     stringField(data, "hook_event"),
			HookID:        stringField(data, "hook_id"),
			HookName:      stringField(data, "hook_name"),
			Outcome:       stringField(data, "outcome"),
		}
		if output, ok := data["output"].(map[string]any); ok {
			msg.Output = output
		}
		if v, ok := data["exit_code"]; ok && v != nil {
			if fv, ok := v.(float64); ok {
				code := int(fv)
				msg.ExitCode = &code
			}
		}
		return msg, nil

	case "model_fallback":
		return &ModelFallbackMessage{
			SystemMessage: base,
			Trigger:       ModelFallbackTrigger(stringField(data, "trigger")),
			Model:         stringField(data, "model"),
			OriginalModel: stringField(data, "original_model"),
		}, nil

	case "worker_shutting_down":
		return &WorkerShuttingDownMessage{
			SystemMessage: base,
			Reason:        stringField(data, "reason"),
		}, nil

	case "session_writes_lost":
		lostRaw, _ := stringSliceFromResponse(data, "lost")
		var lost []SessionWritesLostKind
		if lostRaw != nil {
			lost = make([]SessionWritesLostKind, len(lostRaw))
			for i, k := range lostRaw {
				lost[i] = SessionWritesLostKind(k)
			}
		}
		transcriptIDs, _ := stringSliceFromResponse(data, "transcript_session_ids")
		return &SessionWritesLostMessage{
			SystemMessage:        base,
			ErrorCode:            SessionWritesLostErrorCode(stringField(data, "error_code")),
			Lost:                 lost,
			TranscriptSessionIDs: transcriptIDs,
			UUID:                 stringField(data, "uuid"),
			SessionID:            stringField(data, "session_id"),
		}, nil

	case "permission_denied_advisory":
		return &PermissionDeniedAdvisoryMessage{
			SystemMessage: base,
			ToolName:      stringField(data, "tool_name"),
			DenialReason:  PermissionDeniedAdvisoryReason(stringField(data, "denial_reason")),
		}, nil

	case "permission_denied":
		return &PermissionDeniedMessage{
			SystemMessage: base,
			ToolName:      stringField(data, "tool_name"),
			ToolInput:     data["tool_input"],
			ToolUseID:     stringField(data, "tool_use_id"),
			Reason:        stringField(data, "reason"),
		}, nil

	default:
		return &base, nil
	}
}

// parsePermissionDenials reads a result's permission_denials array. Entries
// that are not objects are skipped; nil when the field is absent or not an
// array.
func parsePermissionDenials(v any) []PermissionDenial {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]PermissionDenial, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, PermissionDenial{
			ToolName:          stringField(m, "tool_name"),
			ToolUseID:         stringField(m, "tool_use_id"),
			ToolInput:         mapField(m, "tool_input"),
			AutoModeUnchecked: AutoModeUnchecked(stringField(m, "auto_mode_unchecked")),
		})
	}
	return out
}

func parseResultMessage(data map[string]any) (*ResultMessage, error) {
	msg := &ResultMessage{
		Subtype:        stringField(data, "subtype"),
		DurationMs:     intField(data, "duration_ms"),
		DurationAPIMs:  intField(data, "duration_api_ms"),
		IsError:        boolField(data, "is_error"),
		NumTurns:       intField(data, "num_turns"),
		SessionID:      stringField(data, "session_id"),
		StopReason:     stringField(data, "stop_reason"),
		TerminalReason: stringField(data, "terminal_reason"),
		FastModeState:  FastModeState(stringField(data, "fast_mode_state")),
		FastModeDisabledReason: FastModeDisabledReason(
			stringField(data, "fast_mode_disabled_reason"),
		),
		Origin:               parseMessageOrigin(data),
		RequestID:            stringField(data, "request_id"),
		Result:               stringField(data, "result"),
		Timestamp:            stringField(data, "timestamp"),
		UserMessageUUID:      stringField(data, "user_message_uuid"),
		UserMessageUUIDs:     stringSliceField(data, "user_message_uuids"),
		ResumeReason:         stringField(data, "resume_reason"),
		StartupFailureReason: stringField(data, "startup_failure_reason"),
		CredentialExpiresAt:  stringField(data, "credential_expires_at"),
	}

	if errors, ok := data["errors"].([]any); ok {
		msg.Errors = errors
	}

	if sd, ok := data["stop_details"].(map[string]any); ok {
		msg.StopDetails = sd
	}

	if icf, ok := data["invalid_config_file"].(map[string]any); ok {
		msg.InvalidConfigFile = &InvalidConfigFile{
			Path:           stringField(icf, "path"),
			IsGlobal:       boolField(icf, "is_global"),
			BackupSearched: boolField(icf, "backup_searched"),
			BackupPath:     stringField(icf, "backup_path"),
		}
	}

	if v, ok := data["api_error_status"]; ok {
		if status := intFromAny(v); status != 0 {
			msg.APIErrorStatus = &status
		}
	}

	if v, ok := data["request_sent_wall_ms"]; ok {
		if wallMs := int64FromAny(v); wallMs != 0 {
			msg.RequestSentWallMs = &wallMs
		}
	}

	if v, ok := data["time_origin_ms"]; ok {
		if ms := int64FromAny(v); ms != 0 {
			msg.TimeOriginMs = &ms
		}
	}
	if v, ok := data["first_stream_post_wall_ms"]; ok {
		if ms := int64FromAny(v); ms != 0 {
			msg.FirstStreamPostWallMs = &ms
		}
	}
	if v, ok := data["first_text_post_wall_ms"]; ok {
		if ms := int64FromAny(v); ms != 0 {
			msg.FirstTextPostWallMs = &ms
		}
	}

	msg.TTFTMs = optionalIntField(data, "ttft_ms")
	msg.TTFTStreamMs = optionalIntField(data, "ttft_stream_ms")
	msg.TimeToRequestMs = optionalIntField(data, "time_to_request_ms")
	msg.TimeToRequestFromSpawnMs = optionalIntField(data, "time_to_request_from_spawn_ms")
	msg.FirstContentFrameMs = optionalIntField(data, "first_content_frame_ms")
	msg.FirstStreamPostMs = optionalIntField(data, "first_stream_post_ms")
	msg.FirstStreamPostAckMs = optionalIntField(data, "first_stream_post_ack_ms")
	msg.FirstStreamPostQueueWaitMs = optionalIntField(data, "first_stream_post_queue_wait_ms")
	msg.FirstTextPostMs = optionalIntField(data, "first_text_post_ms")
	msg.FirstTextPostQueueWaitMs = optionalIntField(data, "first_text_post_queue_wait_ms")
	msg.WarmSpareClaimed = optionalBoolField(data, "warm_spare_claimed")
	if v := stringField(data, "first_stream_post_queued_behind"); v != "" {
		msg.FirstStreamPostQueuedBehind = FirstStreamPostQueuedBehind(v)
	}
	if v := stringField(data, "first_text_post_queued_behind"); v != "" {
		msg.FirstTextPostQueuedBehind = FirstStreamPostQueuedBehind(v)
	}

	msg.QueuedTurnCount = optionalIntField(data, "queued_turn_count")
	msg.ResultIndex = optionalIntField(data, "result_index")
	msg.PermissionDenials = parsePermissionDenials(data["permission_denials"])

	if cost, ok := data["total_cost_usd"].(float64); ok {
		msg.TotalCostUSD = &cost
	}
	if usage, ok := data["usage"].(map[string]any); ok {
		msg.Usage = usage
	}
	if mu, ok := data["modelUsage"].(map[string]any); ok {
		msg.ModelUsage = parseModelUsage(mu)
	}
	msg.StructuredOutput = data["structured_output"]

	if dtu, ok := data["deferred_tool_use"].(map[string]any); ok {
		msg.DeferredToolUse = &DeferredToolUse{
			ToolUseID: stringField(dtu, "tool_use_id"),
			ToolName:  stringField(dtu, "tool_name"),
			ToolInput: mapField(dtu, "tool_input"),
		}
	}

	msg.RawData = data

	return msg, nil
}

// parseModelUsage converts the CLI's raw modelUsage map (model name ->
// per-model usage/cost fields) into typed ModelUsage entries.
func parseModelUsage(raw map[string]any) map[string]ModelUsage {
	result := make(map[string]ModelUsage, len(raw))
	for model, v := range raw {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		result[model] = ModelUsage{
			InputTokens:                         intField(m, "inputTokens"),
			OutputTokens:                        intField(m, "outputTokens"),
			ThinkingTokens:                      optionalIntField(m, "thinkingTokens"),
			CacheReadInputTokens:                intField(m, "cacheReadInputTokens"),
			CacheCreationInputTokens:            intField(m, "cacheCreationInputTokens"),
			CacheCreationEphemeral5mInputTokens: optionalIntField(m, "cacheCreationEphemeral5mInputTokens"),
			CacheCreationEphemeral1hInputTokens: optionalIntField(m, "cacheCreationEphemeral1hInputTokens"),
			WebSearchRequests:                   intField(m, "webSearchRequests"),
			CostUSD:                             float64FromAny(m["costUSD"]),
			ContextWindow:                       intField(m, "contextWindow"),
			MaxOutputTokens:                     intField(m, "maxOutputTokens"),
			CanonicalModel:                      stringField(m, "canonicalModel"),
			Provider:                            stringField(m, "provider"),
			CostBasis:                           stringField(m, "costBasis"),
		}
	}
	return result
}

func parseStreamEvent(data map[string]any) (*StreamEvent, error) {
	event, _ := data["event"].(map[string]any)
	return &StreamEvent{
		UUID:             stringField(data, "uuid"),
		SessionID:        stringField(data, "session_id"),
		Event:            event,
		ParentToolUseID:  stringField(data, "parent_tool_use_id"),
		UserMessageUUID:  stringField(data, "user_message_uuid"),
		UserMessageUUIDs: stringSliceField(data, "user_message_uuids"),
		ResumeReason:     stringField(data, "resume_reason"),
	}, nil
}

func parseConversationResetMessage(data map[string]any) (*ConversationResetMessage, error) {
	for _, field := range []string{"new_conversation_id", "uuid", "session_id"} {
		if _, ok := data[field].(string); !ok {
			return nil, &MessageParseError{
				SDKError: SDKError{Message: fmt.Sprintf("Missing required field in conversation_reset message: %q", field)},
				Data:     data,
			}
		}
	}

	return &ConversationResetMessage{
		NewConversationID: stringField(data, "new_conversation_id"),
		UUID:              stringField(data, "uuid"),
		SessionID:         stringField(data, "session_id"),
		Trigger:           ConversationResetTrigger(stringField(data, "trigger")),
		UserMessageUUID:   stringField(data, "user_message_uuid"),
		Timestamp:         stringField(data, "timestamp"),
	}, nil
}

func parseRateLimitEvent(data map[string]any) (*RateLimitEvent, error) {
	event := &RateLimitEvent{
		Type:      stringField(data, "type"),
		UUID:      stringField(data, "uuid"),
		SessionID: stringField(data, "session_id"),
	}

	// Extract rate_limit_info from nested map if present
	if rl, exists := data["rate_limit_info"]; exists {
		if infoMap, ok := rl.(map[string]any); ok {
			event.RateLimitInfo = parseRateLimitInfo(infoMap)
		} else if rl != nil {
			return nil, &MessageParseError{
				SDKError: SDKError{Message: "rate_limit_info has wrong type"},
				Data:     data,
			}
		}
	}

	return event, nil
}

func parseRateLimitInfo(m map[string]any) RateLimitInfo {
	info := RateLimitInfo{
		Status: RateLimitStatus(stringField(m, "status")),
	}
	info.ResetsAt = optionalStringField(m, "resets_at")
	info.RateLimitType = optionalStringField(m, "rate_limit_type")
	info.OverageStatus = optionalStringField(m, "overage_status")
	info.OverageResetsAt = optionalStringField(m, "overage_resets_at")
	info.OverageDisabledReason = optionalStringField(m, "overage_disabled_reason")
	info.ErrorCode = optionalStringField(m, "error_code")
	info.LimitScope = optionalStringField(m, "limit_scope")
	if v, ok := m["utilization"].(float64); ok {
		info.Utilization = &v
	}
	if v, ok := m["can_user_purchase_credits"].(bool); ok {
		info.CanUserPurchaseCredits = &v
	}
	if v, ok := m["has_chargeable_saved_payment_method"].(bool); ok {
		info.HasChargeableSavedPaymentMethod = &v
	}
	info.OverageEnabled = optionalBoolField(m, "overage_enabled")
	return info
}

func parseToolProgressMessage(data map[string]any) (*ToolProgressMessage, error) {
	msg := &ToolProgressMessage{
		ToolUseID:       stringField(data, "tool_use_id"),
		ToolName:        stringField(data, "tool_name"),
		ParentToolUseID: optionalStringField(data, "parent_tool_use_id"),
		TaskID:          stringField(data, "task_id"),
		UUID:            stringField(data, "uuid"),
		SessionID:       stringField(data, "session_id"),
		Heartbeat:       boolField(data, "heartbeat"),
		SubagentType:    stringField(data, "subagent_type"),
		Description:     stringField(data, "description"),
	}

	if v, ok := data["elapsed_time_seconds"].(float64); ok {
		msg.ElapsedTimeSeconds = v
	}

	if sr, ok := data["subagent_retry"].(map[string]any); ok {
		retry := &SubagentRetryInfo{
			AgentID:       stringField(sr, "agent_id"),
			Attempt:       intField(sr, "attempt"),
			MaxRetries:    intField(sr, "max_retries"),
			RetryDelayMs:  intField(sr, "retry_delay_ms"),
			ErrorCategory: stringField(sr, "error_category"),
		}
		if v, ok := sr["error_status"]; ok {
			if status := intFromAny(v); status != 0 {
				retry.ErrorStatus = &status
			}
		}
		msg.SubagentRetry = retry
	}

	return msg, nil
}

func parseContentBlocks(raw []any) ([]ContentBlock, error) {
	blocks := make([]ContentBlock, 0, len(raw))
	for _, item := range raw {
		blockMap, ok := item.(map[string]any)
		if !ok {
			return nil, &MessageParseError{
				SDKError: SDKError{
					Message: fmt.Sprintf("Invalid content block: expected object, got %T", item),
				},
			}
		}
		blockType, _ := blockMap["type"].(string)
		switch blockType {
		case "text":
			text, _ := blockMap["text"].(string)
			blocks = append(blocks, TextBlock{Text: text})
		case "thinking":
			thinking, _ := blockMap["thinking"].(string)
			signature, _ := blockMap["signature"].(string)
			blocks = append(blocks, ThinkingBlock{Thinking: thinking, Signature: signature})
		case "image", "document":
			blocks = append(blocks, Base64Block{Type: blockType, Source: parseBase64Source(blockMap)})
		case "tool_use":
			id, _ := blockMap["id"].(string)
			name, _ := blockMap["name"].(string)
			input, _ := blockMap["input"].(map[string]any)
			blocks = append(blocks, ToolUseBlock{ID: id, Name: name, Input: input})
		case "tool_result":
			toolUseID, _ := blockMap["tool_use_id"].(string)
			block := ToolResultBlock{ToolUseID: toolUseID, Content: blockMap["content"]}
			if isErr, ok := blockMap["is_error"].(bool); ok {
				block.IsError = &isErr
			}
			blocks = append(blocks, block)
		case "server_tool_use":
			id, _ := blockMap["id"].(string)
			name, _ := blockMap["name"].(string)
			input, _ := blockMap["input"].(map[string]any)
			blocks = append(blocks, ServerToolUseBlock{
				ID:    id,
				Name:  ServerToolName(name),
				Input: input,
			})
		case "advisor_tool_result", "server_tool_result":
			toolUseID, _ := blockMap["tool_use_id"].(string)
			content, _ := blockMap["content"].(map[string]any)
			blocks = append(blocks, ServerToolResultBlock{
				ToolUseID: toolUseID,
				Content:   content,
			})
		}
	}
	return blocks, nil
}

func parseBase64Source(blockMap map[string]any) Base64Source {
	source, _ := blockMap["source"].(map[string]any)
	if source == nil {
		return Base64Source{}
	}
	return Base64Source{
		Type:      stringField(source, "type"),
		MediaType: stringField(source, "media_type"),
		Data:      stringField(source, "data"),
	}
}

// parseMessageOrigin extracts the "origin" field shared by result and user
// messages. Returns nil when the key is absent or not a JSON object.
func parseMessageOrigin(data map[string]any) *MessageOrigin {
	origin, ok := data["origin"].(map[string]any)
	if !ok {
		return nil
	}
	return &MessageOrigin{
		Kind:         MessageOriginKind(stringField(origin, "kind")),
		Server:       stringField(origin, "server"),
		From:         stringField(origin, "from"),
		Name:         stringField(origin, "name"),
		SenderTaskID: stringField(origin, "senderTaskId"),
		Body:         stringField(origin, "body"),
		FromMode:     stringField(origin, "fromMode"),
		Subkind:      stringField(origin, "subkind"),
		FireReason:   stringField(origin, "fireReason"),
		RunID:        stringField(origin, "runId"),
	}
}

func parseToolResultMeta(data map[string]any) *ToolResultMeta {
	meta, ok := data["tool_result_meta"].(map[string]any)
	if !ok {
		return nil
	}
	return &ToolResultMeta{
		NonExecutionKind: stringField(meta, "non_execution_kind"),
		UserFeedback:     stringField(meta, "user_feedback"),
	}
}

func parseAssistantContextUsage(m map[string]any) *AssistantContextUsage {
	cu := &AssistantContextUsage{
		Model:        stringField(m, "model"),
		TotalTokens:  intField(m, "total_tokens"),
		RawMaxTokens: intField(m, "raw_max_tokens"),
		Percentage:   intField(m, "percentage"),
	}

	if ol, ok := m["over_limit"].(map[string]any); ok {
		cu.OverLimit = &AssistantContextUsageOverLimit{
			TokensOver: intField(ol, "tokens_over"),
			Kind:       stringField(ol, "kind"),
		}
	}

	if rawCategories, ok := m["categories"].([]any); ok {
		for _, rc := range rawCategories {
			if c, ok := rc.(map[string]any); ok {
				cu.Categories = append(cu.Categories, AssistantContextUsageCategory{
					ID:     stringField(c, "id"),
					Name:   stringField(c, "name"),
					Tokens: intField(c, "tokens"),
					Kind:   stringField(c, "kind"),
				})
			}
		}
	}

	if rawTools, ok := m["mcp_tools"].([]any); ok {
		for _, rt := range rawTools {
			if t, ok := rt.(map[string]any); ok {
				cu.MCPTools = append(cu.MCPTools, AssistantContextUsageMCPTool{
					Name:       stringField(t, "name"),
					ServerName: stringField(t, "server_name"),
					Tokens:     intField(t, "tokens"),
				})
			}
		}
	}

	if rawFiles, ok := m["memory_files"].([]any); ok {
		for _, rf := range rawFiles {
			if f, ok := rf.(map[string]any); ok {
				cu.MemoryFiles = append(cu.MemoryFiles, AssistantContextUsageMemoryFile{
					Path:   stringField(f, "path"),
					Type:   stringField(f, "type"),
					Tokens: intField(f, "tokens"),
				})
			}
		}
	}

	if rawAgents, ok := m["agents"].([]any); ok {
		for _, ra := range rawAgents {
			if a, ok := ra.(map[string]any); ok {
				cu.Agents = append(cu.Agents, AssistantContextUsageAgent{
					AgentType: stringField(a, "agent_type"),
					Source:    stringField(a, "source"),
					Tokens:    intField(a, "tokens"),
				})
			}
		}
	}

	if rawSkills, ok := m["skills"].([]any); ok {
		for _, rs := range rawSkills {
			if s, ok := rs.(map[string]any); ok {
				cu.Skills = append(cu.Skills, AssistantContextUsageSkill{
					Name:       stringField(s, "name"),
					Source:     stringField(s, "source"),
					PluginName: stringField(s, "plugin_name"),
					Tokens:     intField(s, "tokens"),
				})
			}
		}
	}

	return cu
}

// parseAssistantUsageReport converts the CLI's raw usage_report map into an
// [AssistantUsageReport].
func parseAssistantUsageReport(m map[string]any) *AssistantUsageReport {
	ur := &AssistantUsageReport{}

	if s, ok := m["session"].(map[string]any); ok {
		session := AssistantUsageReportSession{
			TotalCostUSD:       float64FromAny(s["total_cost_usd"]),
			TotalAPIDurationMs: intField(s, "total_api_duration_ms"),
			TotalDurationMs:    intField(s, "total_duration_ms"),
			TotalLinesAdded:    intField(s, "total_lines_added"),
			TotalLinesRemoved:  intField(s, "total_lines_removed"),
		}
		if mu, ok := s["model_usage"].(map[string]any); ok {
			session.ModelUsage = parseModelUsage(mu)
		}
		ur.Session = session
	}

	if rl, ok := m["rate_limits"].(map[string]any); ok {
		rateLimits := &AssistantUsageReportRateLimits{}

		if rawLimits, ok := rl["limits"].([]any); ok {
			for _, rawLimit := range rawLimits {
				l, ok := rawLimit.(map[string]any)
				if !ok {
					continue
				}
				entry := AssistantUsageReportLimit{
					Kind:     stringField(l, "kind"),
					Group:    stringField(l, "group"),
					Percent:  float64FromAny(l["percent"]),
					ResetsAt: stringField(l, "resets_at"),
					Severity: stringField(l, "severity"),
					IsActive: optionalBoolField(l, "is_active"),
				}
				if sc, ok := l["scope"].(map[string]any); ok {
					scope := &AssistantUsageReportScope{}
					if mo, ok := sc["model"].(map[string]any); ok {
						scope.Model = &AssistantUsageReportScopeLabel{DisplayName: stringField(mo, "display_name")}
					}
					if su, ok := sc["surface"].(map[string]any); ok {
						scope.Surface = &AssistantUsageReportScopeLabel{DisplayName: stringField(su, "display_name")}
					}
					entry.Scope = scope
				}
				rateLimits.Limits = append(rateLimits.Limits, entry)
			}
		}

		if eu, ok := rl["extra_usage"].(map[string]any); ok {
			rateLimits.ExtraUsage = &AssistantUsageReportExtraUsage{
				IsEnabled:    boolField(eu, "is_enabled"),
				MonthlyLimit: optionalIntField(eu, "monthly_limit"),
				UsedCredits:  optionalIntField(eu, "used_credits"),
				Utilization:  optionalFloat64Field(eu, "utilization"),
				Currency:     stringField(eu, "currency"),
			}
		}

		ur.RateLimits = rateLimits
	}

	return ur
}

func parseTaskUsage(v any) TaskUsage {
	m, ok := v.(map[string]any)
	if !ok {
		return TaskUsage{}
	}
	return TaskUsage{
		TotalTokens: intFromAny(m["total_tokens"]),
		ToolUses:    intFromAny(m["tool_uses"]),
		DurationMs:  intFromAny(m["duration_ms"]),
	}
}

// parseMcpResourceLinks parses a raw resource_links array (as found on a
// task_notification message) into [McpResourceLink] values. Returns nil when
// v is not a non-empty array, matching the field's omitempty/absent contract.
func parseMcpResourceLinks(v any) []McpResourceLink {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	var links []McpResourceLink
	for _, rl := range raw {
		l, ok := rl.(map[string]any)
		if !ok {
			continue
		}
		link := McpResourceLink{
			URI:         stringField(l, "uri"),
			Name:        stringField(l, "name"),
			Title:       stringField(l, "title"),
			Description: stringField(l, "description"),
			MimeType:    stringField(l, "mimeType"),
			Size:        optionalIntField(l, "size"),
		}
		if ann, ok := l["annotations"].(map[string]any); ok {
			link.Annotations = ann
		}
		links = append(links, link)
	}
	return links
}

// Helper functions for extracting typed fields from maps.

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func intField(m map[string]any, key string) int {
	return intFromAny(m[key])
}

// intFieldOr reads key from m, or fallback when key is absent.
func intFieldOr(m map[string]any, key, fallback string) int {
	if _, ok := m[key]; ok {
		return intField(m, key)
	}
	return intField(m, fallback)
}

func intFromAny(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	default:
		return 0
	}
}

func int64FromAny(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	default:
		return 0
	}
}

func float64FromAny(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func boolField(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func optionalStringField(m map[string]any, key string) *string {
	v, ok := m[key].(string)
	if !ok {
		return nil
	}
	return &v
}

func optionalBoolField(m map[string]any, key string) *bool {
	v, ok := m[key].(bool)
	if !ok {
		return nil
	}
	return &v
}

func optionalFloat64Field(m map[string]any, key string) *float64 {
	if _, ok := m[key]; !ok {
		return nil
	}
	v := float64FromAny(m[key])
	return &v
}

func optionalIntField(m map[string]any, key string) *int {
	if _, ok := m[key]; !ok {
		return nil
	}
	v := intField(m, key)
	return &v
}

// parseCommandLifecycleMessage builds a CommandLifecycleMessage from either
// shape: the top-level frame, whose command id is command_uuid and whose uuid
// is the event's own, or the older system subtype, whose uuid is the command's.
func parseCommandLifecycleMessage(base SystemMessage, data map[string]any) *CommandLifecycleMessage {
	msg := &CommandLifecycleMessage{
		SystemMessage: base,
		State:         CommandLifecycleState(stringField(data, "state")),
		SessionID:     stringField(data, "session_id"),
	}
	if cmd := stringField(data, "command_uuid"); cmd != "" {
		msg.CommandUUID = cmd
		msg.UUID = stringField(data, "uuid")
	} else {
		msg.CommandUUID = stringField(data, "uuid")
	}
	return msg
}
