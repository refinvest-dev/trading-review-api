package deletionworkset

// ArtifactWorkspaceUnreferenced checks the computed namespace p.storage_key
// against source locators for every Book, including Books outside this request.
const ArtifactWorkspaceUnreferenced = `NOT EXISTS (
    SELECT 1 FROM trading_source_artifacts owned
    WHERE lower(owned.object_key) LIKE 'workspaces/data/' || p.storage_key || '/%'
       OR (lower(owned.object_key) LIKE 'objects/' || p.storage_key || '/%'
           AND lower(owned.object_key) LIKE '%.publishing')
)`
