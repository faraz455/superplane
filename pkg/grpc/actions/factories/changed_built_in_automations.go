package factories

import (
	"context"
	"encoding/json"
	"slices"

	log "github.com/sirupsen/logrus"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
	"gorm.io/gorm"
)

// CountChangedBuiltInAutomations returns, for each template, how many
// installed automations differ from what a reset would save. An installed
// automation differs after an update of SuperPlane, or after a person edited
// it. It saves nothing.
func CountChangedBuiltInAutomations(ctx context.Context, deps IntakeDependencies) (map[string]int, error) {
	db := database.DB(ctx)
	organizations, err := models.ListOrganizations(db)
	if err != nil {
		return nil, err
	}

	changed := map[string]int{}
	for _, organization := range organizations {
		factoryList, err := models.ListFactories(db, organization.ID)
		if err != nil {
			return nil, err
		}
		for i := range factoryList {
			if err := countChangedFactoryAutomations(db, &factoryList[i], deps, changed); err != nil {
				return nil, err
			}
		}
	}
	return changed, nil
}

func countChangedFactoryAutomations(db *gorm.DB, factory *models.Factory, deps IntakeDependencies, changed map[string]int) error {
	canvasList, err := factory.ListCanvases(db)
	if err != nil {
		return err
	}
	for i := range canvasList {
		current, err := buildCurrentBuiltInAutomation(db, factory, &canvasList[i], "", deps)
		if err != nil {
			// The reset of this automation fails with the same error and shows it.
			log.WithError(err).Warnf("compare built-in automation %s", canvasList[i].ID)
			continue
		}
		if current != nil && current.differsFromLive() {
			changed[current.templateID]++
		}
	}
	return nil
}

// differsFromLive compares what the automation does. It ignores positions and
// everything that SuperPlane fills in when it publishes a version.
func (c *currentBuiltInAutomation) differsFromLive() bool {
	return !slices.Equal(automationBehavior(c.nodes, c.edges), automationBehavior(c.live.Nodes, c.live.Edges))
}

func automationBehavior(nodes []models.Node, edges []models.Edge) []string {
	names := make(map[string]string, len(nodes))
	behavior := make([]string, 0, len(nodes)+len(edges))
	for _, node := range nodes {
		names[node.ID] = node.Name
		behavior = append(behavior, behaviorText(node.Name, node.Type, node.Ref, node.Configuration, node.Concurrency))
	}
	for _, edge := range edges {
		behavior = append(behavior, behaviorText(names[edge.SourceID], names[edge.TargetID], edge.Channel))
	}
	slices.Sort(behavior)
	return behavior
}

// behaviorText is JSON, because a saved number and a number from a template
// can have different types in Go.
func behaviorText(values ...any) string {
	text, err := json.Marshal(values)
	if err != nil {
		return err.Error()
	}
	return string(text)
}
