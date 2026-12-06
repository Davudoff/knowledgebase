CREATE TABLE users(id bigserial PRIMARY KEY,login text UNIQUE NOT NULL, hash text NOT NULL, role text NOT NULL CHECK(role IN ('admin','editor','reader')),blocked boolean NOT NULL DEFAULT false);
CREATE TABLE sessions(token bytea PRIMARY KEY,uid bigint REFERENCES users,expires timestamptz DEFAULT now()+interval '12 hours');
ALTER TABLE categories ADD parent bigint REFERENCES categories, ADD restricted boolean NOT NULL DEFAULT false;
CREATE TABLE section_access(section bigint REFERENCES categories ON DELETE CASCADE,uid bigint REFERENCES users,level text NOT NULL CHECK(level IN ('read','edit')),PRIMARY KEY(section,uid));
CREATE FUNCTION allowed(sec bigint,writing boolean) RETURNS boolean LANGUAGE sql STABLE AS $$
WITH RECURSIVE path AS (
 SELECT id,parent,restricted FROM categories WHERE id=sec
 UNION SELECT c.id,c.parent,c.restricted FROM categories c JOIN path p ON c.id=p.parent
)
SELECT EXISTS(SELECT FROM users u WHERE u.id=current_setting('kb.uid')::bigint AND NOT blocked AND
(role='admin' OR ((NOT writing OR role='editor') AND NOT EXISTS(
 SELECT FROM path p WHERE p.restricted AND NOT EXISTS(
 SELECT FROM section_access s WHERE s.section=p.id AND s.uid=u.id AND (NOT writing OR level='edit'))))))
$$;
ALTER TABLE articles ADD archived boolean NOT NULL DEFAULT false;
CREATE TABLE versions(id bigserial PRIMARY KEY,article bigint REFERENCES articles ON DELETE CASCADE, author bigint REFERENCES users,created timestamptz DEFAULT now(),title text,body text, tags text[]);
CREATE INDEX ON versions(article);
INSERT INTO versions(article,title,body,tags) SELECT id,title,body_md,ARRAY(SELECT name FROM tags JOIN article_tags ON tag_id=tags.id WHERE article_id=a.id ORDER BY name) FROM articles a;
CREATE FUNCTION snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO versions(article,author,title,body,tags) VALUES(NEW.id,current_setting('kb.uid')::bigint,NEW.title,NEW.body_md,ARRAY(SELECT name FROM tags JOIN article_tags ON tag_id=tags.id WHERE article_id=NEW.id ORDER BY name));
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER version AFTER INSERT OR UPDATE ON articles DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION snapshot();
CREATE TABLE attachments(id bigserial PRIMARY KEY,article bigint REFERENCES articles ON DELETE CASCADE,name text NOT NULL,data bytea NOT NULL CHECK(octet_length(data)<=10485760));
CREATE INDEX ON attachments(article);
CREATE TABLE audit(id bigserial PRIMARY KEY,uid bigint REFERENCES users,created timestamptz DEFAULT now(),action text,target text);