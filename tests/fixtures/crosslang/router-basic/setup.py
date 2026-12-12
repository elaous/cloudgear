from cloudgear import functions

METHOD_GET = "GET"

router = functions.Router("aws", artifact="build/python/app.zip", architecture="arm64", function_name="api")


@router.url(METHOD_GET, "/health", name="GET /health", public=True)
def health(event, context):
    return {"status": "ok"}


@router.url("POST", "/echo/{id}", name="echo-by-id", request=True)
def echo(event, context):
    return event


router.url("*", "/proxy", lambda event, context: relay(event, context, health), name="* /proxy")


def relay(event, context, next):
    return next(event, context)


handler = router.lambda_handler()
