package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// treeNode is an entity on its way into the tree.
type treeNode struct {
	item     *TreeItem
	parentID uuid.UUID
}

func (n *treeNode) isLocation() bool {
	return n.item.Type == string(EntityPathTypeLocation)
}

// Tree reads the group's entities in one flat query and nests them here. SQLite
// has no index on entity_children, so walking the tree in SQL gets slow (#1827).
func (r *EntityRepository) Tree(ctx context.Context, gid uuid.UUID, tq TreeQuery) ([]TreeItem, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Tree",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("query.all_types", tq.AllTypes),
			attribute.Bool("query.with_items", tq.WithItems),
		))
	defer span.End()

	nodes, err := r.treeNodes(ctx, gid)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}

	_, buildSpan := entityTracer().Start(ctx, "repo.EntityRepository.Tree.build",
		trace.WithAttributes(attribute.Int("nodes.count", len(nodes))))
	defer buildSpan.End()

	byID := lo.KeyBy(nodes, func(n *treeNode) uuid.UUID { return n.item.ID })
	up := make(map[uuid.UUID]uuid.UUID, len(nodes))
	for _, n := range nodes {
		up[n.item.ID] = n.parentID
		if !tq.AllTypes && n.item.LocationID != nil {
			if loc, ok := byID[*n.item.LocationID]; ok && loc.isLocation() {
				up[n.item.ID] = loc.item.ID
			}
		}
	}
	breakLoops(nodes, up)

	shown := func(n *treeNode) bool { return tq.AllTypes || tq.WithItems || n.isLocation() }
	roots := []*TreeItem{}
	for _, n := range nodes {
		if !shown(n) {
			continue
		}
		parent, ok := byID[up[n.item.ID]]
		for ok && !shown(parent) {
			parent, ok = byID[up[parent.item.ID]]
		}
		switch {
		case ok:
			parent.item.Children = append(parent.item.Children, n.item)
		case tq.AllTypes || n.isLocation():
			roots = append(roots, n.item)
		}
	}

	span.SetAttributes(
		attribute.Int("nodes.count", len(nodes)),
		attribute.Int("tree.roots.count", len(roots)),
	)
	return lo.Map(roots, func(item *TreeItem, _ int) TreeItem { return *item }), nil
}

func (r *EntityRepository) treeNodes(ctx context.Context, gid uuid.UUID) ([]*treeNode, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Tree.query")
	defer span.End()

	isLocation := locationTypeSQL("et")
	rows, err := r.db.Sql().QueryContext(ctx, `
		SELECT   e.id,
				 e.name,
				 COALESCE(e.asset_id, 0),
				 e.entity_children,
				 e.entity_location_entities,
				 et.id,
				 CASE WHEN `+isLocation+` THEN 'location' ELSE 'item' END AS node_type,
				 et.color,
				 et.icon
		FROM     entities e
		JOIN     entity_types et ON et.id = e.entity_type_entities
		WHERE    e.group_entities = $1
		ORDER BY node_type DESC, -- sort locations before items
				 lower(e.name),
				 e.id`, gid)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var nodes []*treeNode
	for rows.Next() {
		item := &TreeItem{Children: []*TreeItem{}}
		var parentID uuid.NullUUID
		if err := rows.Scan(&item.ID, &item.Name, &item.AssetID, &parentID, &item.LocationID, &item.TypeID, &item.Type, &item.Color, &item.Icon); err != nil {
			recordSpanError(span, err)
			return nil, err
		}
		nodes = append(nodes, &treeNode{item: item, parentID: parentID.UUID})
	}
	if err := rows.Err(); err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	return nodes, nil
}

// breakLoops makes sure following up always ends, so no entity drops out of the
// tree. A loop through a stored-in override goes back to the parent, a loop of
// parents is cut open.
func breakLoops(nodes []*treeNode, up map[uuid.UUID]uuid.UUID) {
	parents := make(map[uuid.UUID]uuid.UUID, len(nodes))
	for _, n := range nodes {
		parents[n.item.ID] = n.parentID
	}

	done := make(map[uuid.UUID]bool, len(nodes))
	for _, n := range nodes {
		path := map[uuid.UUID]bool{}
		for cur := n.item.ID; cur != uuid.Nil && !done[cur]; {
			if !path[cur] {
				path[cur] = true
				cur = up[cur]
				continue
			}
			if up[cur] != parents[cur] {
				up[cur] = parents[cur]
			} else {
				up[cur] = uuid.Nil
			}
			clear(path)
			cur = n.item.ID
		}
		for id := range path {
			done[id] = true
		}
	}
}
