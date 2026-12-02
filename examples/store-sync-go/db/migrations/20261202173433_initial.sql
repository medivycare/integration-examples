-- Create "variant_map" table
CREATE TABLE `variant_map` (
  `sku` text NULL,
  `variant_id` text NOT NULL,
  `name` text NOT NULL,
  `sell_price` real NULL,
  `updated_at` text NOT NULL,
  PRIMARY KEY (`sku`)
);
-- Create "orders" table
CREATE TABLE `orders` (
  `id` integer NULL PRIMARY KEY AUTOINCREMENT,
  `shop_order_id` text NOT NULL,
  `medivy_sale_id` text NULL,
  `status` text NOT NULL,
  `idempotency_key` text NOT NULL,
  `last_error` text NULL,
  `created_at` text NOT NULL,
  CHECK (status IN ('pending', 'recorded', 'failed'))
);
-- Create index "orders_shop_order_id" to table: "orders"
CREATE UNIQUE INDEX `orders_shop_order_id` ON `orders` (`shop_order_id`);
-- Create "sync_state" table
CREATE TABLE `sync_state` (
  `name` text NULL,
  `cursor` text NOT NULL,
  PRIMARY KEY (`name`)
);
