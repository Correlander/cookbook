package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
	"unicode/utf8"

	"Cookbook_Database_Backend/internal/menus"
)

const (
	// A plan this long past its serving time belongs to a finished meal.
	finishedMealAge   = 6 * time.Hour
	maxMealPeople     = 1000
	maxDishMinutes    = 2880
	maxDishStep       = 200
	maxBoughtPerDish  = 200
	maxBoughtKeyRunes = 300
	maxAmountRunes    = 2000
)

var errMealPlanChanged = errors.New("someone else moved this dish")

// mealPlan is how far one meal has got. Everyone who opens the menu shares it.
type mealPlan struct {
	// ServeAt is in milliseconds since 1970, as browsers count time.
	ServeAt *int64 `json:"serve_at"`
	People  *int   `json:"people"`
	// Dishes is keyed by menu entry ID.
	Dishes map[string]mealPlanDish `json:"dishes"`
}

type mealPlanDish struct {
	// Minutes is entered by hand for a dish whose recipe has no times.
	Minutes *int `json:"minutes"`
	// Step is nil until the dish is started. The number of steps means it is ready.
	Step *int `json:"step"`
	// Bought holds the amount bought for this dish, by ingredient. Keeping it by
	// dish means nobody is told the ingredients of a recipe they can't read.
	Bought map[string]string `json:"bought"`
}

type mealPlanResponse struct {
	mealPlan
	// MenuVersion lets an open page notice that the dishes changed.
	MenuVersion int `json:"menu_version"`
}

// mealPlanChange is one tap. Action says which of the other fields are used.
type mealPlanChange struct {
	Action  string `json:"action"`
	ServeAt *int64 `json:"serve_at"`
	People  *int   `json:"people"`
	EntryID string `json:"entry_id"`
	Minutes *int   `json:"minutes"`
	// From is the step the person was looking at. If the dish has moved since,
	// the change is refused, so a phone that is behind can't move it back.
	From  *int         `json:"from"`
	Step  *int         `json:"step"`
	Items []boughtItem `json:"items"`
}

type boughtItem struct {
	EntryID string `json:"entry_id"`
	Key     string `json:"key"`
	// Amount is what was bought, or nil to take the tick away.
	Amount *string `json:"amount"`
}

func (h apiHandler) mealPlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	plan, err := mealMenuUsecase{db: h.db}.readPlan(r.Context(), authenticatedUser(r), r.PathValue("id"))
	if err != nil {
		writeMenuError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h apiHandler) changeMealPlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var change mealPlanChange
	if !decodeJSON(w, r, &change) {
		return
	}
	plan, err := mealMenuUsecase{db: h.db}.changePlan(r.Context(), authenticatedUser(r), r.PathValue("id"), change)
	if err != nil {
		writeMenuError(w, err)
		return
	}
	// Every tap while cooking or shopping comes here, which would bury the audit log.
	markTransactionalAuditSuccess(r)
	writeJSON(w, http.StatusOK, plan)
}

func (u mealMenuUsecase) readPlan(ctx context.Context, actor, menuID string) (mealPlanResponse, error) {
	tx, err := u.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return mealPlanResponse{}, err
	}
	defer tx.Rollback()
	menu, err := u.projectOne(ctx, tx, actor, menuID)
	if err != nil {
		return mealPlanResponse{}, err
	}
	plan, err := loadMealPlan(ctx, tx, menuID, time.Now())
	if err != nil {
		return mealPlanResponse{}, err
	}
	return plan.forReader(menu), tx.Commit()
}

func (u mealMenuUsecase) changePlan(ctx context.Context, actor, menuID string, change mealPlanChange) (mealPlanResponse, error) {
	tx, err := u.db.BeginTx(ctx, nil)
	if err != nil {
		return mealPlanResponse{}, err
	}
	defer tx.Rollback()
	menu, err := u.projectOne(ctx, tx, actor, menuID)
	if err != nil {
		return mealPlanResponse{}, err
	}
	plan, err := loadMealPlan(ctx, tx, menuID, time.Now())
	if err != nil {
		return mealPlanResponse{}, err
	}
	readable := make(map[string]bool, len(menu.Entries))
	inMenu := make(map[string]bool, len(menu.Entries))
	for _, entry := range menu.Entries {
		inMenu[entry.ID] = true
		readable[entry.ID] = entry.Available
	}
	if err := plan.apply(change, readable); err != nil {
		return mealPlanResponse{}, err
	}
	for id := range plan.Dishes {
		if !inMenu[id] {
			delete(plan.Dishes, id)
		}
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		return mealPlanResponse{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meal_plans(menu_id,plan_json) VALUES(?,?) ON CONFLICT(menu_id) DO UPDATE SET plan_json=excluded.plan_json`, menuID, string(encoded)); err != nil {
		return mealPlanResponse{}, fmt.Errorf("save meal plan: %w", err)
	}
	return plan.forReader(menu), tx.Commit()
}

func (u mealMenuUsecase) projectOne(ctx context.Context, tx *sql.Tx, actor, menuID string) (mealMenuResponse, error) {
	item, err := u.store.Get(ctx, tx, menuID)
	if err != nil {
		return mealMenuResponse{}, err
	}
	projected, err := u.project(ctx, tx, actor, []menus.Menu{item})
	if err != nil {
		return mealMenuResponse{}, err
	}
	return projected[0], nil
}

func loadMealPlan(ctx context.Context, tx *sql.Tx, menuID string, now time.Time) (mealPlan, error) {
	plan := mealPlan{}
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT plan_json FROM meal_plans WHERE menu_id=?`, menuID).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mealPlan{}, fmt.Errorf("read meal plan: %w", err)
	}
	if err == nil {
		if err := json.Unmarshal([]byte(raw), &plan); err != nil {
			return mealPlan{}, fmt.Errorf("decode meal plan: %w", err)
		}
	}
	if plan.Dishes == nil {
		plan.Dishes = map[string]mealPlanDish{}
	}
	if plan.ServeAt != nil && now.Sub(time.UnixMilli(*plan.ServeAt)) > finishedMealAge {
		plan.ServeAt = nil
		plan.clearSteps()
		plan.clearBought()
	}
	return plan, nil
}

// apply makes one change. readable holds the dishes this person may read.
func (p *mealPlan) apply(change mealPlanChange, readable map[string]bool) error {
	switch change.Action {
	case "set_serve_at":
		// The range keeps the time within what a browser can show.
		if change.ServeAt != nil && (*change.ServeAt < 0 || *change.ServeAt > 8_640_000_000_000_000) {
			return menus.ErrInvalid
		}
		p.ServeAt = change.ServeAt
	case "set_people":
		if change.People != nil && (*change.People < 1 || *change.People > maxMealPeople) {
			return menus.ErrInvalid
		}
		p.People = change.People
	case "set_minutes":
		if change.Minutes == nil || *change.Minutes < 1 || *change.Minutes > maxDishMinutes {
			return menus.ErrInvalid
		}
		if !readable[change.EntryID] {
			return menus.ErrEntry
		}
		dish := p.Dishes[change.EntryID]
		dish.Minutes = change.Minutes
		p.Dishes[change.EntryID] = dish
	case "set_step":
		if change.Step != nil && (*change.Step < 0 || *change.Step > maxDishStep) {
			return menus.ErrInvalid
		}
		if !readable[change.EntryID] {
			return menus.ErrEntry
		}
		dish := p.Dishes[change.EntryID]
		if !sameStep(dish.Step, change.From) {
			return errMealPlanChanged
		}
		dish.Step = change.Step
		p.Dishes[change.EntryID] = dish
	case "set_bought":
		return p.setBought(change.Items, readable)
	case "clear_steps":
		p.clearSteps()
	case "clear_bought":
		p.clearBought()
	default:
		return menus.ErrInvalid
	}
	return nil
}

func (p *mealPlan) setBought(items []boughtItem, readable map[string]bool) error {
	if len(items) == 0 || len(items) > menus.MaxEntries {
		return menus.ErrInvalid
	}
	for _, item := range items {
		if utf8.RuneCountInString(item.Key) > maxBoughtKeyRunes || (item.Amount != nil && utf8.RuneCountInString(*item.Amount) > maxAmountRunes) {
			return menus.ErrInvalid
		}
		if !readable[item.EntryID] {
			return menus.ErrEntry
		}
		dish := p.Dishes[item.EntryID]
		if dish.Bought == nil {
			dish.Bought = map[string]string{}
		}
		if item.Amount == nil {
			delete(dish.Bought, item.Key)
		} else {
			dish.Bought[item.Key] = *item.Amount
		}
		if len(dish.Bought) > maxBoughtPerDish {
			return menus.ErrLimit
		}
		p.Dishes[item.EntryID] = dish
	}
	return nil
}

func (p *mealPlan) clearSteps() {
	for id, dish := range p.Dishes {
		dish.Step = nil
		p.Dishes[id] = dish
	}
}

func (p *mealPlan) clearBought() {
	for id, dish := range p.Dishes {
		dish.Bought = nil
		p.Dishes[id] = dish
	}
}

// forReader leaves out every dish whose recipe can't be opened, such as one in
// the trash.
func (p mealPlan) forReader(menu mealMenuResponse) mealPlanResponse {
	dishes := map[string]mealPlanDish{}
	for _, entry := range menu.Entries {
		if dish, ok := p.Dishes[entry.ID]; ok && entry.Available {
			if dish.Bought == nil {
				dish.Bought = map[string]string{}
			}
			dishes[entry.ID] = dish
		}
	}
	return mealPlanResponse{mealPlan: mealPlan{ServeAt: p.ServeAt, People: p.People, Dishes: dishes}, MenuVersion: menu.Version}
}

func sameStep(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
