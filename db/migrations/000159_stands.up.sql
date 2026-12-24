-- Stands, mirrored from central (its 000271): a discount list can ask the
-- cashier which rail or table a product came from, and price it by the answer.
--
-- deal_uid: the deal the option gives in place of a percent ('' for none); a
-- fixed price is a deal of one unit, "1 for $10".
ALTER TABLE discount_list_option_items ADD COLUMN deal_uid text not null default '';
-- asks: the list asks this option itself, in place of the ones the product
-- asks (product_sale_options), in sort_order.
ALTER TABLE discount_list_option_items ADD COLUMN asks integer not null default 0;
ALTER TABLE discount_list_option_items ADD COLUMN sort_order integer not null default 0;
