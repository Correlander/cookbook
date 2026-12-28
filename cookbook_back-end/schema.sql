-- The whole database. A new site gets exactly this when it first starts.
--
-- There are no upgrade steps yet: a database made from a different version of
-- this file is refused when the app starts. Keep it that way until Cookbook has
-- a release that people run.

-- The site

CREATE TABLE instance_settings (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  site_name TEXT NOT NULL DEFAULT 'Cookbook',
  palette TEXT NOT NULL DEFAULT 'garden' CHECK (palette IN ('garden','plum')),
  anonymous_home_preset TEXT NOT NULL DEFAULT 'library_first' CHECK (anonymous_home_preset IN ('library_first','discovery_first')),
  public_instance INTEGER NOT NULL DEFAULT 0 CHECK (public_instance IN (0, 1)),
  registration_policy TEXT NOT NULL DEFAULT 'invite_only' CHECK (registration_policy IN ('open', 'invite_only', 'disabled')),
  registration_policy_configured INTEGER NOT NULL DEFAULT 0 CHECK (registration_policy_configured IN (0, 1)),
  revision_retention_days INTEGER NOT NULL DEFAULT 365 CHECK (revision_retention_days IN (0, 7, 30, 90, 365)),
  audit_retention_days INTEGER NOT NULL DEFAULT 365 CHECK (audit_retention_days IN (0, 7, 30, 90, 365)),
  courses_enabled INTEGER NOT NULL DEFAULT 0 CHECK (courses_enabled IN (0, 1)),
  embeds_enabled INTEGER NOT NULL DEFAULT 0 CHECK (embeds_enabled IN (0, 1)),
  share_links_enabled INTEGER NOT NULL DEFAULT 0 CHECK (share_links_enabled IN (0, 1))
);

CREATE TABLE library_instance_identity (
  singleton_id INTEGER PRIMARY KEY CHECK (singleton_id=1),
  instance_id TEXT NOT NULL UNIQUE
    CHECK (length(instance_id)=32 AND instance_id NOT GLOB '*[^0-9a-f]*')
);

CREATE TABLE instance_authority (
  singleton_id INTEGER PRIMARY KEY CHECK (singleton_id = 1),
  owner_user_id TEXT REFERENCES users(id) ON DELETE RESTRICT,
  owner_claimed_at TEXT,
  generation INTEGER NOT NULL DEFAULT 0 CHECK (generation >= 0),
  CHECK (
    (owner_user_id IS NULL AND owner_claimed_at IS NULL AND generation = 0)
    OR (owner_user_id IS NOT NULL AND owner_claimed_at IS NOT NULL AND generation >= 1)
  )
);

CREATE TABLE instance_owner_transfers (
  id TEXT PRIMARY KEY,
  from_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  to_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  state TEXT NOT NULL CHECK (state IN ('pending','accepted','cancelled','expired')),
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  completed_at TEXT,
  CHECK (from_user_id <> to_user_id)
);
CREATE UNIQUE INDEX one_pending_owner_transfer
  ON instance_owner_transfers(state) WHERE state = 'pending';

CREATE TABLE audit_events (
  id TEXT PRIMARY KEY,
  actor_id TEXT REFERENCES users(id) ON DELETE SET NULL,
  action TEXT NOT NULL,
  resource_type TEXT NOT NULL,
  resource_id TEXT NOT NULL DEFAULT '',
  response_status INTEGER NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX idx_audit_events_created ON audit_events(created_at DESC,id);

-- People and signing in

CREATE TABLE users (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL,
  is_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
  created_at TEXT NOT NULL
);

CREATE TABLE invitations (
  id TEXT PRIMARY KEY,
  token_hash TEXT NOT NULL UNIQUE,
  email TEXT NOT NULL,
  cookbook_id TEXT REFERENCES cookbooks(id) ON DELETE CASCADE,
  role TEXT NOT NULL DEFAULT 'viewer' CHECK (role IN ('viewer', 'editor')),
  invited_by TEXT NOT NULL REFERENCES users(id),
  expires_at TEXT NOT NULL,
  accepted_at TEXT,
  revoked_at TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX idx_invitations_email_state ON invitations(email,accepted_at,revoked_at,expires_at);
CREATE UNIQUE INDEX idx_invitations_pending_email_scope ON invitations(COALESCE(cookbook_id,''),lower(email)) WHERE accepted_at IS NULL AND revoked_at IS NULL;

CREATE TABLE email_challenges (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL,
  display_name TEXT NOT NULL DEFAULT '',
  invitation_id TEXT REFERENCES invitations(id),
  token_hash TEXT NOT NULL UNIQUE,
  expires_at TEXT NOT NULL,
  consumed_at TEXT,
  attempts INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
CREATE INDEX idx_email_challenges_email_created ON email_challenges(email, created_at DESC);
CREATE INDEX idx_email_challenges_created ON email_challenges(created_at, id);

CREATE TABLE sessions (
  id TEXT NOT NULL,
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  user_agent TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_expiry ON sessions(expires_at, token_hash);
CREATE UNIQUE INDEX idx_sessions_id ON sessions(id);

CREATE TABLE webauthn_credentials (
  credential_id BLOB PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL DEFAULT 'Passkey',
  credential_json TEXT NOT NULL,
  created_at TEXT NOT NULL,
  last_used_at TEXT
);
CREATE INDEX idx_webauthn_credentials_user ON webauthn_credentials(user_id);

CREATE TABLE passkey_enrollment_grants (
  id TEXT PRIMARY KEY,
  token_hash BLOB NOT NULL UNIQUE,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  purpose TEXT NOT NULL CHECK (purpose='initial_passkey_registration'),
  issued_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  consumed_at TEXT,
  revoked_at TEXT,
  failed_attempts INTEGER NOT NULL DEFAULT 0 CHECK (failed_attempts BETWEEN 0 AND 8)
);
CREATE UNIQUE INDEX idx_passkey_enrollment_active_user ON passkey_enrollment_grants(user_id,purpose)
  WHERE consumed_at IS NULL AND revoked_at IS NULL;

CREATE TABLE webauthn_ceremonies (
  id TEXT PRIMARY KEY,
  user_id TEXT REFERENCES users(id) ON DELETE CASCADE,
  purpose TEXT NOT NULL CHECK (purpose IN ('registration','login','initial_registration')),
  session_data TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  enrollment_grant_id TEXT REFERENCES passkey_enrollment_grants(id) ON DELETE CASCADE
);
CREATE INDEX idx_webauthn_ceremonies_expiry ON webauthn_ceremonies(expires_at);
CREATE UNIQUE INDEX idx_webauthn_ceremonies_enrollment_grant ON webauthn_ceremonies(enrollment_grant_id)
  WHERE enrollment_grant_id IS NOT NULL;

CREATE TABLE auth_rate_limits (
  bucket_key TEXT PRIMARY KEY,
  window_start INTEGER NOT NULL,
  request_count INTEGER NOT NULL
);
CREATE INDEX idx_auth_rate_limits_window ON auth_rate_limits(window_start, bucket_key);

CREATE TABLE creator_profiles (
  creator_id TEXT NOT NULL PRIMARY KEY
    CHECK (length(creator_id)=32 AND creator_id NOT GLOB '*[^0-9a-f]*'),
  user_id TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
  public_name TEXT NOT NULL
    CHECK (length(CAST(public_name AS BLOB))<=320
      AND length(public_name)<=80
      AND instr(public_name,char(0))=0),
  bio TEXT NOT NULL DEFAULT ''
    CHECK (length(CAST(bio AS BLOB))<=1000 AND instr(bio,char(0))=0),
  visibility TEXT NOT NULL DEFAULT 'private'
    CHECK (visibility IN ('private','instance')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  CHECK (visibility='private' OR length(public_name) BETWEEN 1 AND 80)
);
CREATE INDEX creator_profiles_visibility_idx ON creator_profiles(visibility,creator_id);

-- Recipes and cookbooks

CREATE TABLE cookbooks (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES users(id),
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  visibility TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private', 'public')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX idx_cookbooks_owner_updated ON cookbooks(owner_id, updated_at DESC);

CREATE TABLE cookbook_memberships (
  cookbook_id TEXT NOT NULL REFERENCES cookbooks(id) ON DELETE CASCADE,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK (role IN ('editor', 'viewer')),
  created_at TEXT NOT NULL,
  PRIMARY KEY (cookbook_id, user_id)
);
CREATE INDEX idx_memberships_user ON cookbook_memberships(user_id, cookbook_id);

CREATE TABLE recipes (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES users(id),
  creator_name TEXT NOT NULL,
  source_recipe_id TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  ingredients_json TEXT NOT NULL DEFAULT '[]',
  steps_json TEXT NOT NULL DEFAULT '[]',
  servings INTEGER NOT NULL DEFAULT 0 CHECK (servings BETWEEN 0 AND 1000),
  prep_time_minutes INTEGER NOT NULL DEFAULT 0 CHECK (prep_time_minutes BETWEEN 0 AND 1440),
  cook_time_minutes INTEGER NOT NULL DEFAULT 0 CHECK (cook_time_minutes BETWEEN 0 AND 1440),
  tags_json TEXT NOT NULL DEFAULT '[]',
  image_path TEXT NOT NULL DEFAULT '',
  visibility TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private', 'public')),
  edit_policy TEXT NOT NULL DEFAULT 'owner_only' CHECK (edit_policy IN ('owner_only', 'cookbook_editors')),
  version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
  deleted_at TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX idx_recipes_owner_updated ON recipes(owner_id, updated_at DESC);
CREATE INDEX idx_recipes_visibility_updated ON recipes(visibility, updated_at DESC);
CREATE INDEX idx_recipes_owner_deleted ON recipes(owner_id,deleted_at);

CREATE TABLE recipe_revisions (
  id TEXT PRIMARY KEY,
  recipe_id TEXT NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
  version INTEGER NOT NULL CHECK (version > 0),
  editor_id TEXT NOT NULL REFERENCES users(id),
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  ingredients_json TEXT NOT NULL,
  steps_json TEXT NOT NULL,
  servings INTEGER NOT NULL DEFAULT 0 CHECK (servings BETWEEN 0 AND 1000),
  prep_time_minutes INTEGER NOT NULL DEFAULT 0 CHECK (prep_time_minutes BETWEEN 0 AND 1440),
  cook_time_minutes INTEGER NOT NULL DEFAULT 0 CHECK (cook_time_minutes BETWEEN 0 AND 1440),
  tags_json TEXT NOT NULL DEFAULT '[]',
  image_path TEXT NOT NULL DEFAULT '',
  visibility TEXT NOT NULL CHECK (visibility IN ('private', 'public')),
  created_at TEXT NOT NULL,
  UNIQUE(recipe_id, version)
);
CREATE INDEX idx_recipe_revisions_recipe_version ON recipe_revisions(recipe_id, version DESC);

CREATE TABLE recipe_publication_policy (
  recipe_id TEXT PRIMARY KEY REFERENCES recipes(id) ON DELETE CASCADE,
  publication_state TEXT NOT NULL CHECK (publication_state IN ('unpublished','published','withdrawn')),
  updated_by TEXT REFERENCES users(id) ON DELETE RESTRICT,
  updated_at TEXT NOT NULL,
  published_at TEXT
);

-- A link that lets anyone who has it read one recipe (share_link.go).
CREATE TABLE recipe_share_links (
  recipe_id TEXT PRIMARY KEY REFERENCES recipes(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL
);

-- However a recipe gets a new owner or goes to the trash, its link stops.
-- Whoever owns it next decides afresh who can read it.
CREATE TRIGGER recipe_share_link_stops
AFTER UPDATE OF owner_id,deleted_at ON recipes
WHEN NEW.owner_id<>OLD.owner_id OR NEW.deleted_at IS NOT NULL
BEGIN DELETE FROM recipe_share_links WHERE recipe_id=NEW.id; END;

CREATE TABLE cookbook_recipes (
  cookbook_id TEXT NOT NULL REFERENCES cookbooks(id) ON DELETE CASCADE,
  recipe_id TEXT NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
  added_by TEXT NOT NULL REFERENCES users(id),
  created_at TEXT NOT NULL,
  PRIMARY KEY (cookbook_id, recipe_id)
);
CREATE INDEX idx_cookbook_recipes_recipe ON cookbook_recipes(recipe_id, cookbook_id);

-- Courses and menus

CREATE TABLE courses (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  creator_name TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  visibility TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private', 'public')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX idx_courses_owner_updated ON courses(owner_id, updated_at DESC);

CREATE TABLE course_lessons (
  id TEXT PRIMARY KEY,
  course_id TEXT NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
  title TEXT NOT NULL,
  content TEXT NOT NULL DEFAULT '',
  recipe_id TEXT REFERENCES recipes(id) ON DELETE SET NULL,
  position INTEGER NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 10000),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX idx_course_lessons_course_position ON course_lessons(course_id, position, id);

CREATE TABLE meal_menus (
  id TEXT NOT NULL PRIMARY KEY
    CHECK (length(id)=32 AND id NOT GLOB '*[^0-9a-f]*'),
  owner_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  title TEXT NOT NULL
    CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 640 AND length(title)<=160
      AND length(trim(title))>0 AND instr(title,char(0))=0),
  note TEXT NOT NULL DEFAULT ''
    CHECK (length(CAST(note AS BLOB))<=16000 AND length(note)<=4000 AND instr(note,char(0))=0),
  creator_name TEXT NOT NULL DEFAULT ''
    CHECK (length(CAST(creator_name AS BLOB))<=320 AND length(creator_name)<=80 AND instr(creator_name,char(0))=0),
  version INTEGER NOT NULL DEFAULT 1 CHECK (typeof(version)='integer' AND version>=1),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX meal_menus_owner_updated ON meal_menus(owner_id,updated_at DESC,id);

CREATE TRIGGER meal_menus_account_limit
BEFORE INSERT ON meal_menus
WHEN (SELECT COUNT(*) FROM meal_menus WHERE owner_id=NEW.owner_id)>=1000
BEGIN SELECT RAISE(ABORT, 'meal menu account limit reached'); END;

CREATE TRIGGER meal_menus_account_limit_on_owner_change
BEFORE UPDATE OF owner_id ON meal_menus
WHEN NEW.owner_id<>OLD.owner_id
  AND (SELECT COUNT(*) FROM meal_menus WHERE owner_id=NEW.owner_id)>=1000
BEGIN SELECT RAISE(ABORT, 'meal menu account limit reached'); END;

CREATE TABLE meal_menu_entries (
  id TEXT NOT NULL PRIMARY KEY
    CHECK (length(id)=32 AND id NOT GLOB '*[^0-9a-f]*'),
  menu_id TEXT NOT NULL REFERENCES meal_menus(id) ON DELETE CASCADE,
  position INTEGER NOT NULL CHECK (typeof(position)='integer' AND position BETWEEN 0 AND 63),
  local_instance_id TEXT
    CHECK (local_instance_id IS NULL OR (length(local_instance_id)=32 AND local_instance_id NOT GLOB '*[^0-9a-f]*')),
  local_recipe_id TEXT
    CHECK (local_recipe_id IS NULL OR (length(local_recipe_id)=32 AND local_recipe_id NOT GLOB '*[^0-9a-f]*')),
  label TEXT NOT NULL DEFAULT ''
    CHECK (length(CAST(label AS BLOB))<=320 AND length(label)<=80 AND instr(label,char(0))=0),
  note TEXT NOT NULL DEFAULT ''
    CHECK (length(CAST(note AS BLOB))<=8000 AND length(note)<=2000 AND instr(note,char(0))=0),
  serving_note TEXT NOT NULL DEFAULT ''
    CHECK (length(CAST(serving_note AS BLOB))<=640 AND length(serving_note)<=160 AND instr(serving_note,char(0))=0),
  CHECK ((local_instance_id IS NULL AND local_recipe_id IS NULL)
      OR (local_instance_id IS NOT NULL AND local_recipe_id IS NOT NULL)),
  UNIQUE(menu_id,position)
);
CREATE INDEX meal_menu_entries_menu_order ON meal_menu_entries(menu_id,position,id);

CREATE TRIGGER meal_menu_entries_count_limit
BEFORE INSERT ON meal_menu_entries
WHEN (SELECT COUNT(*) FROM meal_menu_entries WHERE menu_id=NEW.menu_id)>=64
BEGIN SELECT RAISE(ABORT, 'meal menu entry limit reached'); END;

CREATE TRIGGER meal_menu_entries_count_limit_on_move
BEFORE UPDATE OF menu_id ON meal_menu_entries
WHEN NEW.menu_id<>OLD.menu_id
  AND (SELECT COUNT(*) FROM meal_menu_entries WHERE menu_id=NEW.menu_id)>=64
BEGIN SELECT RAISE(ABORT, 'meal menu entry limit reached'); END;

-- Cooking one menu: serving time, people, and each dish's step and shopping
-- ticks. meal_plan.go defines the JSON. Everyone on the site shares it.
CREATE TABLE meal_plans (
  menu_id TEXT NOT NULL PRIMARY KEY REFERENCES meal_menus(id) ON DELETE CASCADE,
  plan_json TEXT NOT NULL CHECK (json_valid(plan_json))
);

-- Who made what

CREATE TABLE content_attributions (
  id TEXT NOT NULL PRIMARY KEY
    CHECK (length(id)=32 AND id NOT GLOB '*[^0-9a-f]*'),
  recipe_id TEXT REFERENCES recipes(id) ON DELETE CASCADE,
  cookbook_id TEXT REFERENCES cookbooks(id) ON DELETE CASCADE,
  course_id TEXT REFERENCES courses(id) ON DELETE CASCADE,
  menu_id TEXT REFERENCES meal_menus(id) ON DELETE CASCADE,
  subject_kind TEXT NOT NULL CHECK (subject_kind IN ('local','external_claim')),
  creator_id TEXT REFERENCES creator_profiles(creator_id) ON DELETE RESTRICT,
  claim_source_instance_id TEXT,
  claim_creator_id TEXT,
  claim_name TEXT,
  role TEXT NOT NULL CHECK (role IN ('creator','contributor','adapter')),
  provenance TEXT NOT NULL,
  created_at TEXT NOT NULL,
  CHECK ((recipe_id IS NOT NULL AND cookbook_id IS NULL AND course_id IS NULL AND menu_id IS NULL)
      OR (recipe_id IS NULL AND cookbook_id IS NOT NULL AND course_id IS NULL AND menu_id IS NULL)
      OR (recipe_id IS NULL AND cookbook_id IS NULL AND course_id IS NOT NULL AND menu_id IS NULL)
      OR (recipe_id IS NULL AND cookbook_id IS NULL AND course_id IS NULL AND menu_id IS NOT NULL)),
  CHECK (
    (subject_kind='local'
      AND creator_id IS NOT NULL
      AND claim_source_instance_id IS NULL
      AND claim_creator_id IS NULL
      AND claim_name IS NULL
      AND ((recipe_id IS NOT NULL AND role='creator' AND provenance='self_asserted_at_creation')
        OR (cookbook_id IS NOT NULL AND role='creator' AND provenance='local_record_creation')
        OR (recipe_id IS NOT NULL AND role='adapter' AND provenance='adapter_source')
        OR (course_id IS NOT NULL AND role='creator' AND provenance='self_asserted_at_creation')
        OR (menu_id IS NOT NULL AND role='creator' AND provenance='self_asserted_at_creation')))
    OR
    (subject_kind='external_claim'
      AND creator_id IS NULL
      AND claim_source_instance_id IS NOT NULL
      AND claim_creator_id IS NOT NULL
      AND length(claim_source_instance_id)=32
      AND claim_source_instance_id NOT GLOB '*[^0-9a-f]*'
      AND length(claim_creator_id)=32
      AND claim_creator_id NOT GLOB '*[^0-9a-f]*'
      AND (claim_name IS NULL OR (length(CAST(claim_name AS BLOB)) BETWEEN 1 AND 320 AND length(claim_name)<=80 AND instr(claim_name,char(0))=0))
      AND length(CAST(provenance AS BLOB)) BETWEEN 1 AND 128
      AND instr(provenance,char(0))=0)
  )
);
CREATE UNIQUE INDEX content_attributions_local_recipe_uq
  ON content_attributions(recipe_id,creator_id,role)
  WHERE recipe_id IS NOT NULL AND subject_kind='local';
CREATE UNIQUE INDEX content_attributions_local_cookbook_uq
  ON content_attributions(cookbook_id,creator_id,role)
  WHERE cookbook_id IS NOT NULL AND subject_kind='local';
CREATE UNIQUE INDEX content_attributions_local_course_uq
  ON content_attributions(course_id,creator_id,role)
  WHERE course_id IS NOT NULL AND subject_kind='local';
CREATE UNIQUE INDEX content_attributions_local_menu_uq
  ON content_attributions(menu_id,creator_id,role)
  WHERE menu_id IS NOT NULL AND subject_kind='local';
CREATE UNIQUE INDEX content_attributions_claim_recipe_uq
  ON content_attributions(recipe_id,claim_source_instance_id,claim_creator_id,role)
  WHERE recipe_id IS NOT NULL AND subject_kind='external_claim';
CREATE UNIQUE INDEX content_attributions_claim_cookbook_uq
  ON content_attributions(cookbook_id,claim_source_instance_id,claim_creator_id,role)
  WHERE cookbook_id IS NOT NULL AND subject_kind='external_claim';
CREATE UNIQUE INDEX content_attributions_claim_course_uq
  ON content_attributions(course_id,claim_source_instance_id,claim_creator_id,role)
  WHERE course_id IS NOT NULL AND subject_kind='external_claim';
CREATE UNIQUE INDEX content_attributions_claim_menu_uq
  ON content_attributions(menu_id,claim_source_instance_id,claim_creator_id,role)
  WHERE menu_id IS NOT NULL AND subject_kind='external_claim';

-- What people saved

CREATE TABLE recipe_bookmarks (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  local_instance_id TEXT NOT NULL
    CHECK (length(local_instance_id)=32 AND local_instance_id NOT GLOB '*[^0-9a-f]*'),
  local_recipe_id TEXT NOT NULL CHECK (length(trim(local_recipe_id))>0),
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX recipe_bookmarks_identity_uq
  ON recipe_bookmarks(user_id,local_instance_id,local_recipe_id);
CREATE INDEX idx_recipe_bookmarks_user_created
  ON recipe_bookmarks(user_id,created_at DESC,id);

CREATE TRIGGER recipe_bookmarks_account_limit
BEFORE INSERT ON recipe_bookmarks
WHEN (SELECT COUNT(*) FROM recipe_bookmarks WHERE user_id=NEW.user_id) >= 10000
BEGIN SELECT RAISE(ABORT, 'recipe bookmark limit reached'); END;

CREATE TABLE cookbook_bookmarks (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  local_instance_id TEXT NOT NULL
    CHECK (length(local_instance_id)=32 AND local_instance_id NOT GLOB '*[^0-9a-f]*'),
  local_cookbook_id TEXT NOT NULL
    CHECK (length(trim(local_cookbook_id)) BETWEEN 1 AND 80 AND instr(local_cookbook_id,char(0))=0),
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX cookbook_bookmarks_identity_uq
  ON cookbook_bookmarks(user_id,local_instance_id,local_cookbook_id);
CREATE INDEX idx_cookbook_bookmarks_user_created
  ON cookbook_bookmarks(user_id,created_at DESC,id);

CREATE TRIGGER cookbook_bookmarks_account_limit
BEFORE INSERT ON cookbook_bookmarks
WHEN (SELECT COUNT(*) FROM cookbook_bookmarks WHERE user_id=NEW.user_id) >= 10000
BEGIN SELECT RAISE(ABORT, 'cookbook bookmark limit reached'); END;

CREATE TABLE course_bookmarks (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  local_instance_id TEXT NOT NULL CHECK (length(local_instance_id)=32 AND local_instance_id NOT GLOB '*[^0-9a-f]*'),
  local_course_id TEXT NOT NULL CHECK (length(trim(local_course_id)) BETWEEN 1 AND 80 AND instr(local_course_id,char(0))=0),
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX course_bookmarks_identity_uq ON course_bookmarks(user_id,local_instance_id,local_course_id);
CREATE INDEX idx_course_bookmarks_user_created ON course_bookmarks(user_id,created_at DESC,id);

CREATE TRIGGER course_bookmarks_account_limit
BEFORE INSERT ON course_bookmarks
WHEN (SELECT COUNT(*) FROM course_bookmarks WHERE user_id=NEW.user_id) >= 10000
BEGIN SELECT RAISE(ABORT, 'course bookmark limit reached'); END;

-- Cookbooks followed on other sites. They belong to the whole site, not to one
-- account. Times are Unix seconds. recipe_json is what the other site sent, after
-- checks, because nothing here edits it or searches inside it.

CREATE TABLE followed_sites (
  id TEXT PRIMARY KEY,
  origin TEXT NOT NULL UNIQUE,
  site_name TEXT NOT NULL,
  everything INTEGER NOT NULL CHECK(everything IN (0,1)),
  offered_recipe_count INTEGER NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('ok','unreachable','withdrawn')),
  etag TEXT NOT NULL,
  last_checked_at INTEGER NOT NULL,
  last_read_at INTEGER NOT NULL
);

-- The cookbooks and single recipes ticked on a site that isn't followed whole.
-- They stay when the other site stops sharing them, in case it does so again.
CREATE TABLE followed_choices (
  site_id TEXT NOT NULL REFERENCES followed_sites(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK(kind IN ('cookbook','recipe')),
  item_id TEXT NOT NULL,
  PRIMARY KEY(site_id,kind,item_id)
);

CREATE TABLE followed_cookbooks (
  site_id TEXT NOT NULL REFERENCES followed_sites(id) ON DELETE CASCADE,
  cookbook_id TEXT NOT NULL,
  position INTEGER NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  PRIMARY KEY(site_id,cookbook_id)
);

CREATE TABLE followed_recipes (
  site_id TEXT NOT NULL REFERENCES followed_sites(id) ON DELETE CASCADE,
  recipe_id TEXT NOT NULL,
  position INTEGER NOT NULL,
  recipe_json TEXT NOT NULL,
  cookbook_ids_json TEXT NOT NULL,
  first_seen_at INTEGER NOT NULL,
  changed_at INTEGER NOT NULL,
  PRIMARY KEY(site_id,recipe_id)
);

-- What a new site starts with. These come last because they check other tables.
INSERT INTO instance_settings(id) VALUES (1);
INSERT INTO library_instance_identity(singleton_id,instance_id) VALUES (1,lower(hex(randomblob(16))));
INSERT INTO instance_authority(singleton_id,generation) VALUES (1,0);
