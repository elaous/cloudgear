# cloudgear Go libraries

`github.com/elaous/cloudgear/pkg/<package>`, one module for the runtime libraries of the Go ecosystem.

## table

A key-value table with a partition key and an optional sort key. On aws it is a DynamoDB table named by
`CLOUDGEAR_TABLE_<NAME>`; it behaves like the TypeScript `@cloudgear/table`.

```go
orders, err := table.New("aws", "orders", table.Schema{PartitionKey: "customer", SortKey: "id"})
created, err := orders.Put(ctx, table.Item{"customer": "ann", "id": "1"}, true) // false when the key is taken
page, err := orders.Query(ctx, table.QueryInput{Partition: "ann", SortBeginsWith: "2026-", Limit: 20})
next, err := orders.Query(ctx, table.QueryInput{Partition: "ann", Limit: 20, StartAfter: page.Next})
```

- Keys are non-empty strings unless `PartitionKeyType` or `SortKeyType` is `table.Number` or `table.Binary`.
- A full page has a `Next` cursor even when nothing follows, as DynamoDB reports it.
- `CLOUDGEAR_TABLE_DRIVER=memory` keeps items in memory for tests (`table.ResetMemory()` empties them).
- `table.WithDriver`, `table.WithRegion` and `table.Register` change the provider's client.

## mail

Sends email from a domain cloudgear verified, through SES on aws; it behaves like the TypeScript `@cloudgear/mail`.

```go
mailer, err := mail.New("aws", "example.com", mail.WithFrom("team@example.com"))
id, err := mailer.Send(ctx, mail.Message{To: []string{"ann@example.org"}, Subject: "Hello", Text: "Hi Ann"})
```

- The sender is `CLOUDGEAR_MAILER_<DOMAIN>`, else `WithFrom`, else `noreply@<domain>`; it MUST be on the domain.
- `CLOUDGEAR_MAIL_DRIVER=memory` keeps messages in memory for tests (`mail.MemorySent()`, `mail.ResetMemory()`).
- `mail.WithDriver`, `mail.WithRegion` and `mail.Register` change the provider's client.
