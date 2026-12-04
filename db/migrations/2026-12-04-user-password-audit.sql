ALTER TABLE auth_user_audit
  MODIFY action ENUM('create','delete','phone_propose','phone_reset','password_set') NOT NULL;
