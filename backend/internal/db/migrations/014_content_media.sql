-- Photos, videos and PDF files attached to FAQ answers and "My house" sections.
-- Exactly one owner per file; deleting the owner deletes the rows (files on disk are removed by the service).

CREATE TABLE content_media (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    faq_id        bigint REFERENCES faq(id) ON DELETE CASCADE,
    house_info_id bigint REFERENCES house_info(id) ON DELETE CASCADE,
    mime          text NOT NULL,
    name          text NOT NULL DEFAULT '',
    size          bigint NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((faq_id IS NULL) <> (house_info_id IS NULL))
);
CREATE INDEX content_media_faq ON content_media (faq_id) WHERE faq_id IS NOT NULL;
CREATE INDEX content_media_house_info ON content_media (house_info_id) WHERE house_info_id IS NOT NULL;
