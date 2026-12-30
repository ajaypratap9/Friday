CREATE TABLE IF NOT EXISTS live_runs (
    owner TEXT NOT NULL,
    task TEXT NOT NULL,
    thread TEXT NOT NULL,
    private INTEGER NOT NULL,
    progress_json TEXT NOT NULL DEFAULT '{}',
    report TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(owner,task),
    FOREIGN KEY(owner,task) REFERENCES tasks(owner,task) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS desk_references (
    owner TEXT NOT NULL, thread TEXT NOT NULL, project TEXT NOT NULL,
    device TEXT NOT NULL, name TEXT NOT NULL, snapshot TEXT NOT NULL,
    expires INTEGER NOT NULL,
    PRIMARY KEY(owner,thread,project,device,name)
);
CREATE TABLE IF NOT EXISTS live_revisions (
    owner TEXT NOT NULL, request_key TEXT NOT NULL, task TEXT NOT NULL, width INTEGER NOT NULL,
    PRIMARY KEY(owner,request_key),
    FOREIGN KEY(owner,task) REFERENCES live_runs(owner,task) ON DELETE CASCADE
);
