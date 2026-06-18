package mcplog

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func New(server string, fields ...zap.Field) *zap.Logger {
	config := zap.NewProductionConfig()
	config.Encoding = "console"
	config.OutputPaths = []string{"stderr"}
	config.ErrorOutputPaths = []string{"stderr"}
	config.EncoderConfig.TimeKey = ""
	config.EncoderConfig.CallerKey = ""
	config.EncoderConfig.StacktraceKey = ""
	config.EncoderConfig.EncodeLevel = zapcore.LowercaseLevelEncoder

	logger, err := config.Build()
	if err != nil {
		panic(err)
	}

	baseFields := []zap.Field{zap.String("server", server)}
	baseFields = append(baseFields, fields...)
	return logger.With(baseFields...)
}

func LoggedTool[I, O any](
	logger *zap.Logger,
	name string,
	handler func(context.Context, *mcp.CallToolRequest, I) (*mcp.CallToolResult, O, error),
) func(context.Context, *mcp.CallToolRequest, I) (*mcp.CallToolResult, O, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, in I) (*mcp.CallToolResult, O, error) {
		logger.Info("tool input received", zap.String("tool", name), zap.String("input_type", fmt.Sprintf("%T", in)))

		result, out, err := handler(ctx, req, in)
		if err != nil {
			logger.Info("tool completed", zap.String("tool", name), zap.String("status", "error"), zap.Error(err))
			return result, out, err
		}

		logger.Info("tool completed", zap.String("tool", name), zap.String("status", "ok"))
		return result, out, nil
	}
}

func LoggedResource(
	logger *zap.Logger,
	name string,
	handler func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error),
) func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	return func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		logger.Info("resource read received", zap.String("resource", name), zap.String("uri", req.Params.URI))

		result, err := handler(ctx, req)
		if err != nil {
			logger.Info("resource read completed", zap.String("resource", name), zap.String("status", "error"), zap.Error(err))
			return result, err
		}

		logger.Info("resource read completed", zap.String("resource", name), zap.String("status", "ok"))
		return result, nil
	}
}

func LoggedPrompt(
	logger *zap.Logger,
	name string,
	handler func(context.Context, *mcp.GetPromptRequest) (*mcp.GetPromptResult, error),
) func(context.Context, *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	return func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		logger.Info("prompt received", zap.String("prompt", name), zap.Any("arguments", req.Params.Arguments))

		result, err := handler(ctx, req)
		if err != nil {
			logger.Info("prompt completed", zap.String("prompt", name), zap.String("status", "error"), zap.Error(err))
			return result, err
		}

		logger.Info("prompt completed", zap.String("prompt", name), zap.String("status", "ok"))
		return result, nil
	}
}
