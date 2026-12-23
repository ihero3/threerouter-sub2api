-- 渠道图片/视频按次定价拆分输入/输出单价。
--
-- 背景：计费模式 image（图片按次）与 video（视频按秒）此前共用单一 per_request_price，
-- 无法区分「输入参考图片」与「输出图片 / 输出视频秒数」的单价。
-- 新增 per_request_input_price / per_request_output_price（默认价与分层价各一套）：
--   - 存量 per_request_price 原样迁移到 per_request_output_price，输入价为 NULL（按 0 处理），
--     保证已有渠道的扣费金额与迁移前完全一致；
--   - per_request_price 列保留，作为旧接口兼容与向后回退值；
--   - token 模式的 image_input_price / image_output_price（$/M token）不受影响。
--
-- 计费口径（image / video 模式）：
--   总费用 = 输入图片张数 × 单次输入图片价 + 输出单位数 × 单次输出图片价
--   其中 image 的输出单位数为生成图片张数，video 的输出单位数为视频秒数 × 视频条数。

ALTER TABLE channel_model_pricing
    ADD COLUMN IF NOT EXISTS per_request_input_price NUMERIC(20, 12),
    ADD COLUMN IF NOT EXISTS per_request_output_price NUMERIC(20, 12);

ALTER TABLE channel_pricing_intervals
    ADD COLUMN IF NOT EXISTS per_request_input_price NUMERIC(20, 12),
    ADD COLUMN IF NOT EXISTS per_request_output_price NUMERIC(20, 12);

UPDATE channel_model_pricing
SET per_request_output_price = per_request_price
WHERE per_request_output_price IS NULL AND per_request_price IS NOT NULL;

UPDATE channel_pricing_intervals
SET per_request_output_price = per_request_price
WHERE per_request_output_price IS NULL AND per_request_price IS NOT NULL;

COMMENT ON COLUMN channel_model_pricing.per_request_input_price IS '按次/图片/视频模式：每张输入参考图片价格（USD），NULL 表示 0';
COMMENT ON COLUMN channel_model_pricing.per_request_output_price IS '按次/图片/视频模式：每张输出图片或每秒输出视频价格（USD），NULL 时回退 per_request_price';
COMMENT ON COLUMN channel_pricing_intervals.per_request_input_price IS '分层：每张输入参考图片价格（USD），NULL 表示 0';
COMMENT ON COLUMN channel_pricing_intervals.per_request_output_price IS '分层：每张输出图片或每秒输出视频价格（USD），NULL 时回退 per_request_price';
