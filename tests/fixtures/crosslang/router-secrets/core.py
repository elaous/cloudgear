from cloudgear import SecretStore, functions

router = functions.Router("aws", artifact="build/python/app.zip")

store = SecretStore("aws", service="ssm", region="eu-west-1")

billing = store.path("/crosslang/prod")
