CREATE TABLE `journal_keys` (
	`medivy_invoice_id` text PRIMARY KEY NOT NULL,
	`idempotency_key` text NOT NULL
);
--> statement-breakpoint
CREATE TABLE `supplier_invoices` (
	`id` text PRIMARY KEY NOT NULL,
	`supplier_id` text NOT NULL,
	`invoice_number` text NOT NULL,
	`invoice_date` text NOT NULL,
	`due_date` text,
	`status` text NOT NULL,
	`lines` text NOT NULL,
	`medivy_invoice_id` text,
	`medivy_total` real,
	`create_key` text NOT NULL,
	`receive_key` text,
	`created_at` integer NOT NULL
);
--> statement-breakpoint
CREATE UNIQUE INDEX `supplier_invoice_uq` ON `supplier_invoices` (`supplier_id`,`invoice_number`);--> statement-breakpoint
CREATE INDEX `supplier_invoice_status` ON `supplier_invoices` (`status`);