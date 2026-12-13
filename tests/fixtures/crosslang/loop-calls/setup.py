from cloudgear import BlobStore, SecretStore, functions

router = functions.Router("aws", artifact="build/python/app.zip")

uploads = BlobStore("aws", "s3://crosslang-loops", path="incoming")

store = SecretStore("aws", service="ssm", region="eu-west-1")

tokens = store.path("/crosslang/loops")


@router.url("POST", "/sync", name="POST /sync")
def sync_all(event, context):
    names = uploads.list("")
    for name in names:
        copy_one(name)
    for _ in range(3):
        tokens.get("RETRY_TOKEN")
    tokens.get("SYNC_TOKEN")
    uploads.put("done", "ok", content_type="text/plain")


def copy_one(name):
    body = uploads.get_text(name)
    uploads.put(name + ".copy", body, content_type="text/plain")


handler = router.lambda_handler()
