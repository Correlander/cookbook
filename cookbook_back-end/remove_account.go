package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

var (
	errCannotRemoveSelf  = errors.New("cannot remove your own account")
	errCannotRemoveOwner = errors.New("cannot remove the instance owner")
	errInvalidRecipient  = errors.New("nobody to hand the account's things to")
)

func (h apiHandler) removeAccount(w http.ResponseWriter, r *http.Request) {
	err := removeAccountForActor(r.Context(), h.db, authenticatedUser(r), r.PathValue("id"), r.URL.Query().Get("give_to"))
	switch {
	case errors.Is(err, ErrInstanceOwnerUnauthorized):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, ErrOwnerAccountNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, errCannotRemoveSelf):
		writeError(w, http.StatusConflict, "cannot_remove_self")
	case errors.Is(err, errCannotRemoveOwner):
		writeError(w, http.StatusConflict, "cannot_remove_instance_owner")
	case errors.Is(err, errInvalidRecipient):
		writeError(w, http.StatusBadRequest, "invalid_recipient")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "storage_error")
	default:
		markTransactionalAuditSuccess(r)
		writeJSON(w, http.StatusOK, map[string]string{"status": "account_removed"})
	}
}

// removeAccountForActor deletes an account and gives everything it owned to
// another one. Whoever may change roles may do this. The last administrator is
// safe, because nobody can remove themselves.
func removeAccountForActor(ctx context.Context, db *sql.DB, actorID, accountID, recipientID string) error {
	return withImmediateSQLiteWriteTx(ctx, db, func(tx sqliteExecutor) error {
		allowed, err := canManageInstanceRolesExec(ctx, tx, actorID)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrInstanceOwnerUnauthorized
		}
		if accountID == actorID {
			return errCannotRemoveSelf
		}
		var email string
		err = tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id=?`, accountID).Scan(&email)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrOwnerAccountNotFound
		}
		if err != nil {
			return err
		}
		var ownsInstance, recipientExists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM instance_authority WHERE owner_user_id=?),EXISTS(SELECT 1 FROM users WHERE id=? AND id<>?)`, accountID, recipientID, accountID).Scan(&ownsInstance, &recipientExists); err != nil {
			return err
		}
		if ownsInstance {
			return errCannotRemoveOwner
		}
		if !recipientExists {
			return errInvalidRecipient
		}
		if err := keepCookNames(ctx, tx, accountID); err != nil {
			return err
		}
		now := timestamp()
		for _, step := range []struct {
			query string
			args  []any
		}{
			// Nothing stays public: as with a transferred recipe, the new owner
			// decides that afresh, and who may edit it.
			{`UPDATE recipe_publication_policy SET publication_state='withdrawn',updated_at=? WHERE publication_state='published' AND recipe_id IN (SELECT id FROM recipes WHERE owner_id=?)`, []any{now, accountID}},
			{`UPDATE recipes SET owner_id=?,edit_policy='owner_only' WHERE owner_id=?`, []any{recipientID, accountID}},
			// The new owner of a cookbook is no longer one of its members.
			{`DELETE FROM cookbook_memberships WHERE user_id=? AND cookbook_id IN (SELECT id FROM cookbooks WHERE owner_id=?)`, []any{recipientID, accountID}},
			{`UPDATE cookbooks SET owner_id=?,visibility=CASE visibility WHEN 'public' THEN 'private' ELSE visibility END WHERE owner_id=?`, []any{recipientID, accountID}},
			{`UPDATE courses SET owner_id=?,visibility='private' WHERE owner_id=?`, []any{recipientID, accountID}},
			{`UPDATE meal_menus SET owner_id=? WHERE owner_id=?`, []any{recipientID, accountID}},
			// Anything still waiting in their mailbox would let them back in.
			{`DELETE FROM email_challenges WHERE email=?`, []any{email}},
			{`DELETE FROM invitations WHERE lower(email)=? AND accepted_at IS NULL`, []any{email}},
			// Sessions, passkeys, memberships and bookmarks go with the account.
			{`DELETE FROM users WHERE id=?`, []any{accountID}},
		} {
			if _, err := tx.ExecContext(ctx, step.query, step.args...); err != nil {
				return err
			}
		}
		return insertInstanceOwnerAudit(ctx, tx, actorID, "account.remove", "account", accountID, http.StatusOK, time.Now())
	})
}

// keepCookNames writes the cook's name as text on what they marked as their
// own, because their profile is about to go. It only writes a name that others
// could already see there.
func keepCookNames(ctx context.Context, tx sqliteExecutor, accountID string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE recipes AS r SET creator_name=`+recipeCookName+` WHERE r.owner_id=? AND r.deleted_at IS NULL`, accountID); err != nil {
		return err
	}
	for _, item := range []struct{ table, column string }{{"recipes", "recipe_id"}, {"courses", "course_id"}, {"meal_menus", "menu_id"}} {
		if _, err := tx.ExecContext(ctx, `UPDATE `+item.table+` SET creator_name=cook.public_name
			FROM content_attributions credit JOIN creator_profiles cook ON cook.creator_id=credit.creator_id
			WHERE credit.`+item.column+`=`+item.table+`.id AND credit.role='creator' AND `+item.table+`.creator_name=''
			AND cook.user_id=? AND cook.visibility='instance'`, accountID); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM content_attributions WHERE creator_id IN (SELECT creator_id FROM creator_profiles WHERE user_id=?)`, accountID)
	return err
}
