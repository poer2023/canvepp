// Package companion defines the authenticated protocol between Canvepp and its iPhone app.
package companion

import (
	"context"
	"errors"
)

const Version = 1
const DefaultPort = 48371

type Project struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Current   bool   `json:"current,omitempty"`
	NodeCount int    `json:"nodeCount,omitempty"`
}

type Reference struct {
	NodeID         string `json:"nodeId"`
	AssetVersionID string `json:"assetVersionId"`
}

type Selection struct {
	ProjectID  string      `json:"projectId"`
	References []Reference `json:"references"`
}

type Node struct {
	ID             string  `json:"id"`
	Kind           string  `json:"kind"`
	Name           string  `json:"name"`
	Text           string  `json:"text,omitempty"`
	SharpCorners   bool    `json:"sharpCorners,omitempty"`
	NoteColor      string  `json:"noteColor,omitempty"`
	AssetVersionID string  `json:"assetVersionId,omitempty"`
	TargetWidth    int     `json:"targetWidth,omitempty"` // Output pixels; Width and Height describe the canvas card.
	TargetHeight   int     `json:"targetHeight,omitempty"`
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
	Width          float64 `json:"width"`
	Height         float64 `json:"height"`
}

type Edge struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

type Params struct {
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Count   int    `json:"count"`
	Quality string `json:"quality,omitempty"`
}

type Run struct {
	ID     string `json:"id"`
	NodeID string `json:"nodeId"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type Board struct {
	Project
	Revision          int       `json:"revision"`
	LayoutRevision    int       `json:"layoutRevision"`
	Nodes             []Node    `json:"nodes"`
	Edges             []Edge    `json:"edges"`
	Selection         Selection `json:"selection"`
	Runs              []Run     `json:"runs"`
	Defaults          Params    `json:"defaults"`
	QualitySelectable bool      `json:"qualitySelectable"`
}

type Command struct {
	ID         string      `json:"id"`
	Kind       string      `json:"kind"` // generate or focus
	ProjectID  string      `json:"projectId"`
	References []Reference `json:"references"`
	NodeID     string      `json:"nodeId,omitempty"` // focus
	Prompt     string      `json:"prompt,omitempty"`
	Params     Params      `json:"params"`
}

type Receipt struct {
	CommandID string   `json:"commandId"`
	Status    string   `json:"status"`
	RunIDs    []string `json:"runIds,omitempty"`
	Message   string   `json:"message,omitempty"`
}

// Events invalidate a cached project directory or board. Clients refetch after reconnecting.
type Event struct {
	Type      string `json:"type"` // projects, board, selection, or run
	ProjectID string `json:"projectId,omitempty"`
}

type Backend interface {
	Projects(context.Context) ([]Project, error)
	Board(context.Context, string) (Board, error)
	// Thumbnail takes the immutable asset version shown by the board.
	Thumbnail(ctx context.Context, projectID, assetVersionID string) ([]byte, string, error)
	Select(context.Context, Selection) (Selection, error)
	Execute(context.Context, Command) (Receipt, error)
	Receipt(context.Context, string) (Receipt, error)
}

type Problem struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

func (p *Problem) Error() string { return p.Message }

func Status(err error) int {
	var problem *Problem
	if errors.As(err, &problem) {
		return problem.Status
	}
	return 500
}
