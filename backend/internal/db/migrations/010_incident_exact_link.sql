-- New requests now join an incident only when they are about exactly its problem.
-- Undo earlier automatic links made through a wider branch (for example an incident on "Apartment"
-- swallowed every apartment request and would have closed them all when resolved).
-- Requests the dispatcher attached by hand (an 'incident' event) and requests of resolved incidents stay as they are.
UPDATE requests r SET incident_id = NULL
FROM incidents i
WHERE r.incident_id = i.id AND i.status = 'active'
  AND r.catalog_node_id IS DISTINCT FROM i.catalog_node_id
  AND NOT EXISTS (SELECT 1 FROM request_events e WHERE e.request_id = r.id AND e.action = 'incident');
