CREATE TABLE `cartridges` (`id` text,`model` text NOT NULL,`status` varchar(20) NOT NULL DEFAULT "InUse",`total_refills` integer DEFAULT 0,`created_at` datetime,`retired_at` datetime,PRIMARY KEY (`id`));
CREATE TABLE `transactions` (`id` text,`cartridge_id` text NOT NULL,`type` varchar(50) NOT NULL,`timestamp` datetime NOT NULL,`comment` text,`deleted_at` datetime,PRIMARY KEY (`id`));
CREATE INDEX `idx_transactions_deleted_at` ON `transactions`(`deleted_at`);
CREATE INDEX `idx_transactions_cartridge_id` ON `transactions`(`cartridge_id`);
CREATE TABLE `cartridge_models` (`id` integer PRIMARY KEY AUTOINCREMENT,`name` text NOT NULL,`usage_count` integer DEFAULT 0,`last_used_at` datetime,`created_at` datetime,`deleted_at` datetime);
CREATE INDEX `idx_cartridge_models_deleted_at` ON `cartridge_models`(`deleted_at`);
CREATE UNIQUE INDEX `idx_cartridge_models_name` ON `cartridge_models`(`name`);
CREATE TABLE `users` (`id` integer PRIMARY KEY AUTOINCREMENT,`username` text NOT NULL,`password` text NOT NULL,`full_name` text,`role` text DEFAULT "user",`disabled` numeric NOT NULL DEFAULT false,`password_change_required` numeric NOT NULL DEFAULT false,`password_version` integer NOT NULL DEFAULT 0,`created_at` datetime,`deleted_at` datetime);
CREATE INDEX `idx_users_deleted_at` ON `users`(`deleted_at`);
CREATE UNIQUE INDEX `idx_users_username` ON `users`(`username`);

-- DDL captured from the original four-model migration. Keep independent of current models.
INSERT INTO cartridges (id, model, status, total_refills) VALUES
 ('A', 'HP', 'Refilling', 7), ('B', 'HP', 'InUse', 0);
INSERT INTO cartridge_models (id, name, usage_count, deleted_at) VALUES
 (5, 'HP', 2, NULL), (7, 'Old', 1, '2025-01-01 08:00:00+00:00');
INSERT INTO users (id, username, password, role, disabled, password_version, deleted_at) VALUES
 (3, 'analyst', 'synthetic-hash', 'analyst', true, 4, NULL),
 (8, 'old', 'unused', 'user', false, 0, '2025-01-01 08:00:00+00:00');

-- A's chronological order differs from insertion order. The 10:00 ties also defeat sorting by ID.
INSERT INTO transactions (id, cartridge_id, type, timestamp, deleted_at) VALUES
 ('send-1', 'A', 'SendToRefill', '2025-01-01 09:00:00+00:00', NULL),
 ('other', 'B', 'Registration', '2025-01-01 09:00:00+00:00', NULL),
 ('deleted', 'A', 'Registration', '2025-01-01 08:00:00+00:00', '2025-01-01 08:15:00+00:00'),
 ('z-receive', 'A', 'ReceiveFromRefill', '2025-01-01 10:00:00+00:00', NULL),
 ('a-send', 'A', 'SendToRefill', '2025-01-01 10:00:00+00:00', NULL);
