-- Issues an AI agent created through the MCP server say so, with the agent's name, like "Claude Code". created_by
-- stays the user it acted for.
ALTER TABLE issues
    ADD COLUMN created_by_agent TEXT;
