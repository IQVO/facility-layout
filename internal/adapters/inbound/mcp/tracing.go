package mcp

import (
	"context"
	"regexp"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// toolNames holds every registered tool name. A call naming anything else is
// traced as "unknown", so a client cannot choose span names.
var toolNames sync.Map

// slugShape is the form of an error slug (ADR-0033).
var slugShape = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// traceToolCalls opens one "mcp.tool <name>" span per tools/call, including
// the calls the SDK refuses before any handler runs. A failed call records
// only the error slug, never the error text, which can quote arguments.
func traceToolCalls(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method != "tools/call" {
			return next(ctx, method, req)
		}
		name := "unknown"
		if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
			if _, known := toolNames.Load(params.Name); known {
				name = params.Name
			}
		}
		ctx, span := otel.Tracer(tracerName).Start(ctx, "mcp.tool "+name,
			trace.WithAttributes(attribute.String("mcp.tool.name", name)))
		defer span.End()

		res, err := next(ctx, method, req)
		if err != nil {
			span.SetStatus(codes.Error, "call_refused")
		} else if result, ok := res.(*mcp.CallToolResult); ok && result.IsError {
			span.SetStatus(codes.Error, errorClass(result))
		}
		return res, err
	}
}

// errorClass is the slug a tool error starts with, or "tool_error".
func errorClass(result *mcp.CallToolResult) string {
	if len(result.Content) > 0 {
		if text, ok := result.Content[0].(*mcp.TextContent); ok {
			slug, _, _ := strings.Cut(text.Text, ":")
			if slugShape.MatchString(slug) {
				return slug
			}
		}
	}
	return "tool_error"
}
