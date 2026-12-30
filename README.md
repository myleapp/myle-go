# myle-go

The official Go SDK of the [Myle API](https://developers.myleapp.fr): typed resources, one error type per
error code (`errors.As`), auto-pagination with Go 1.23 iterators, idempotent retries, `ETag` / `If-Match`.
Standard library only, Go ≥ 1.23. Generated from the API's OpenAPI document by `sdk/generator` (Apache-2.0).

SDK version `0.5.0`, built against `Myle-API-Version: 2026-11-21`.

```sh
go get github.com/myleapp/myle-go
```

```go
import "github.com/myleapp/myle-go"

client := myle.NewClient() // reads MYLE_API_KEY; or myle.NewClient(myle.WithAPIKey("…"))
me, err := client.Me.Get(ctx)
org := client.Organization("organization_…")
```

## Five common tasks

### List, page after page

```go
params := &myle.ArticleListParams{Status: []myle.ArticleStatus{myle.ArticleStatusActive}, Limit: myle.Int(200)}
for article, err := range org.Articles.List(ctx, params).All() { // follows nextCursor
	if err != nil {
		return err
	}
	fmt.Println(article.Number, article.Name)
}

page, err := org.Articles.List(ctx, nil).FirstPage() // one page: page.Data, page.HasMore(), page.NextPage()
firstThousand, err := org.Companies.List(ctx, &myle.CompanyListParams{Q: myle.String("gaec")}).CollectMax(1000)
```

### Create

```go
article, err := org.Articles.Create(ctx, &myle.ArticleCreateParams{
	Number:  "A0012",
	Name:    "Foin de prairie",
	VatRate: "5.5",
	Tags:    myle.Value([]string{"fourrage"}),
})
```

Every create sends an `Idempotency-Key`, generated once and reused by its retries: a create retried after a
network error never creates twice. `myle.IdempotencyKey("order-2026-0042")` chooses it;
`article.LastResponse().IdempotentReplayed` tells a replay.

### Update only the version you read (`If-Match`)

```go
article, err := org.Articles.Get(ctx, "article_…")
updated, err := org.Articles.Update(ctx, article.ID, &myle.ArticleUpdateParams{
	Name:             myle.String("Foin de luzerne"), // sent
	AccountingNumber: myle.Null[string](),            // sent as null: cleared
	// a member left out is unchanged
}, myle.IfMatch(article)) // or myle.IfMatch(myle.ETag(`"3"`))
var stale *myle.CorePreconditionFailedError
if errors.As(err, &stale) {
	// someone changed it since: read it again
}
fmt.Println(updated.ETag())
```

### Handle errors

```go
_, err := org.Articles.Barcodes.Create(ctx, "article_…", &myle.ArticleBarcodeCreateParams{
	Value:  "3017620422003",
	Format: myle.BarcodeFormatEan13,
})
var duplicate *myle.ArticleBarcodeDuplicateError
var conflict *myle.ConflictError
var apiErr *myle.APIError
var connErr *myle.ConnectionError
switch {
case errors.As(err, &duplicate): // the code's type, with its typed Context
	fmt.Println("already there:", duplicate.Context.Value)
case errors.As(err, &conflict): // its status's type
	fmt.Println(conflict.Code)
case errors.As(err, &apiErr): // any error answer
	fmt.Println(apiErr.Status, apiErr.Code, apiErr.Message, apiErr.RequestID)
case errors.As(err, &connErr): // no answer (*myle.TimeoutError for a timeout)
	fmt.Println(connErr)
}
```

### Download an invoice's PDF

```go
file, err := org.Invoices.DownloadPDF(ctx, "invoice_…", &myle.GetInvoicePDFParams{
	Format: myle.Value(myle.GetInvoicePDFFormatFacturx), // the Factur-X; the plain PDF by default
})
if err != nil {
	return err
}
err = file.Save(cmp.Or(file.Filename, "invoice.pdf"))
```

A method answering a file returns a `*myle.FileDownload`: `Data` (the bytes as received, never decoded),
`Filename` (from `Content-Disposition`: `filename*=UTF-8''…` first, else `filename`, cut to its last path
segment so it never names another directory; `""` when the API sent none), `ContentType` and `Response`
(status, headers, `RequestID`); `Save(path)` writes the bytes. It sends `Accept: application/pdf`, never an
idempotency key nor `If-Match`; retries and typed errors are those of any call. The JSON `Get` keeps
`Accept: application/json`.

## The client

```go
client := myle.NewClient(
	myle.WithAPIKey("…"),                     // default: MYLE_API_KEY (an organization or a user key, opaque)
	myle.WithAPIVersion("2026-11-21"),          // the Myle-API-Version sent; default: myle.APIVersion
	myle.WithBaseURL("https://api.myleapp.fr"), // default: MYLE_BASE_URL, else this
	myle.WithMaxRetries(2),                     // network errors, 429 and 5xx (when safe to repeat)
	myle.WithTimeout(60*time.Second),           // per attempt, the body included; 0 for none
	myle.WithAcceptLanguage("fr"),              // the language of error messages; English by default
	myle.WithHTTPClient(httpClient),            // a proxy, a custom transport
	myle.WithDeprecationHandler(func(n myle.DeprecationNotice) { log.Print(n) }), // nil: silent
)
```

Resources follow the API's paths: `client.Organization(id).Articles` is `/organizations/{id}/articles`,
`client.Me` is `/me`. Every method takes a `context.Context`, the ids of its path, then its params (a
pointer to its `XxxParams` struct, `nil` for none: the body's members and the list's filters together),
then request options: `myle.IfMatch`, `myle.IdempotencyKey` where the operation takes them,
`myle.AcceptLanguage`, `myle.Header`, `myle.MaxRetries`, `myle.Timeout`. The context bounds the whole
call, retries included; its cancellation is returned as it is (`context.Canceled`).

**Optional and null.** A member of a request that may be left out is a `myle.Opt[T]`: its zero value is
absent (not sent), `myle.String("x")` / `myle.Int(3)` / `myle.Value(v)` send a value, `myle.Null[T]()`
sends `null`, which clears the member in a merge patch (`Update`). Required members are plain fields. In
responses, a member that may be `null` is a pointer (`*string`, `*myle.Money`), a list is a slice.

**Enums are open**: `myle.ArticleStatus` is a `string` type with known constants
(`myle.ArticleStatusActive`); a value this SDK does not know yet arrives as it is. Unknown members of an
answer are ignored by the structs and kept in `LastResponse().Body`.

## Errors

Every error answer of the API is returned as the type of its error code, which wraps the type of its HTTP
status (`*myle.ConflictError`, `*myle.NotFoundError`…), which wraps `*myle.APIError`: `errors.As` matches
at each level. `Code` is stable, `Context` is typed by the code, `Message` is the human sentence (French or
English: never parse it), `RequestID` is what support asks for, `RetryAfter` is set when the API sent one.
An unknown code arrives as its status's type. A network failure is a `*myle.ConnectionError`
(`*myle.TimeoutError` for a timeout); a call needing a key without one returns `myle.ErrMissingAPIKey`
before sending.

| Code | Status | Type |
|---|---|---|
| `core.bad-request` | 400 | `*myle.CoreBadRequestError` |
| `core.api-version-unsupported` | — | `*myle.CoreAPIVersionUnsupportedError` |
| `core.module-required` | 402 | `*myle.CoreModuleRequiredError` |
| `core.subscription-required` | 402 | `*myle.CoreSubscriptionRequiredError` |
| `core.plan-limit-reached` | 402 | `*myle.CorePlanLimitReachedError` |
| `core.not-found` | 404 | `*myle.CoreNotFoundError` |
| `core.method-not-allowed` | 405 | `*myle.CoreMethodNotAllowedError` |
| `core.not-acceptable` | 406 | `*myle.CoreNotAcceptableError` |
| `core.conflict` | 409 | `*myle.CoreConflictError` |
| `core.precondition-failed` | 412 | `*myle.CorePreconditionFailedError` |
| `core.payload-too-large` | 413 | `*myle.CorePayloadTooLargeError` |
| `core.unsupported-media-type` | 415 | `*myle.CoreUnsupportedMediaTypeError` |
| `core.validation-failed` | 422 | `*myle.CoreValidationFailedError` |
| `core.idempotency-key-reused` | 422 | `*myle.CoreIdempotencyKeyReusedError` |
| `core.idempotency-key-in-use` | 409 | `*myle.CoreIdempotencyKeyInUseError` |
| `core.rate-limited` | 429 | `*myle.CoreRateLimitedError` |
| `core.internal-error` | 500 | `*myle.CoreInternalError` |
| `core.bad-gateway` | 502 | `*myle.CoreBadGatewayError` |
| `core.unavailable` | 503 | `*myle.CoreUnavailableError` |
| `auth.credential.missing` | 401 | `*myle.AuthCredentialMissingError` |
| `auth.credential.invalid` | 401 | `*myle.AuthCredentialInvalidError` |
| `auth.credential.expired` | 401 | `*myle.AuthCredentialExpiredError` |
| `auth.credential.revoked` | 401 | `*myle.AuthCredentialRevokedError` |
| `auth.right.missing` | 403 | `*myle.AuthRightMissingError` |
| `auth.email.unconfirmed` | 403 | `*myle.AuthEmailUnconfirmedError` |
| `auth.session.refused` | 403 | `*myle.AuthSessionRefusedError` |
| `auth.api-key.organization-not-allowed` | 403 | `*myle.AuthAPIKeyOrganizationNotAllowedError` |
| `auth.session.required` | 403 | `*myle.AuthSessionRequiredError` |
| `auth.step-up.required` | 403 | `*myle.AuthStepUpRequiredError` |
| `auth.api-key.limit-reached` | 409 | `*myle.AuthAPIKeyLimitReachedError` |
| `articles.barcode.duplicate` | 409 | `*myle.ArticleBarcodeDuplicateError` |
| `articles.barcode.outside-company-prefix` | 422 | `*myle.ArticleBarcodeOutsideCompanyPrefixError` |
| `crm.company.identifier-required` | 422 | `*myle.CrmCompanyIdentifierRequiredError` |
| `crm.company.invalid-identifier` | 422 | `*myle.CrmCompanyInvalidIdentifierError` |
| `crm.company.invalid-siret` | 422 | `*myle.CrmCompanyInvalidSiretError` |
| `crm.company.accounting-number-taken` | 409 | `*myle.CrmCompanyAccountingNumberTakenError` |
| `crm.postal-address.referenced` | 409 | `*myle.CrmPostalAddressReferencedError` |
| `billing.invoice.not-a-draft` | 409 | `*myle.BillingInvoiceNotADraftError` |
| `billing.invoice.stripe-imported` | 409 | `*myle.BillingInvoiceStripeImportedError` |
| `billing.invoice.foreign-article` | 422 | `*myle.BillingInvoiceForeignArticleError` |
| `billing.invoice.out-of-scope-reference` | 422 | `*myle.BillingInvoiceOutOfScopeReferenceError` |
| `billing.invoice.partial-credit-note` | 409 | `*myle.BillingInvoicePartialCreditNoteError` |
| `billing.invoice.facturx-unavailable` | 409 | `*myle.BillingInvoiceFacturxUnavailableError` |
| `billing.invoice.not-payable` | 409 | `*myle.BillingInvoiceNotPayableError` |
| `billing.invoice.already-paid` | 409 | `*myle.BillingInvoiceAlreadyPaidError` |
| `billing.invoice.credit-note-linked` | 409 | `*myle.BillingInvoiceCreditNoteLinkedError` |
| `billing.payment.not-removable` | 409 | `*myle.BillingPaymentNotRemovableError` |
| `billing.payment.stripe-collected` | 409 | `*myle.BillingPaymentStripeCollectedError` |
| `billing.invoice.not-creditable` | 409 | `*myle.BillingInvoiceNotCreditableError` |
| `billing.invoice.already-credited` | 409 | `*myle.BillingInvoiceAlreadyCreditedError` |
| `billing.invoice.deposit-deducted` | 409 | `*myle.BillingInvoiceDepositDeductedError` |
| `billing.invoice.einvoice-required` | 409 | `*myle.BillingInvoiceEinvoiceRequiredError` |
| `billing.invoice.recipient-unsubscribed` | — | `*myle.BillingInvoiceRecipientUnsubscribedError` |
| `billing.invoice.transition-refused` | 409 | `*myle.BillingInvoiceTransitionRefusedError` |
| `billing.invoice.generated-credit-note` | 409 | `*myle.BillingInvoiceGeneratedCreditNoteError` |
| `billing.invoice.not-editable` | 409 | `*myle.BillingInvoiceNotEditableError` |
| `billing.invoice.not-reinvoiceable` | 409 | `*myle.BillingInvoiceNotReinvoiceableError` |
| `billing.invoice.already-reinvoiced` | 409 | `*myle.BillingInvoiceAlreadyReinvoicedError` |
| `billing.invoice.not-a-credit-note` | 409 | `*myle.BillingInvoiceNotACreditNoteError` |
| `billing.invoice.correction-fixed` | 409 | `*myle.BillingInvoiceCorrectionFixedError` |
| `billing.invoice.not-correctable` | 409 | `*myle.BillingInvoiceNotCorrectableError` |
| `billing.invoice.not-duplicable` | — | `*myle.BillingInvoiceNotDuplicableError` |
| `billing.invoice.reinvoice-skipped` | — | `*myle.BillingInvoiceReinvoiceSkippedError` |
| `billing.invoice.reinvoice-conflict` | — | `*myle.BillingInvoiceReinvoiceConflictError` |
| `quotations.quotation.transition-refused` | 409 | `*myle.QuotationQuotationTransitionRefusedError` |
| `quotations.quotation.not-extendable` | 409 | `*myle.QuotationQuotationNotExtendableError` |
| `quotations.quotation.converted` | 409 | `*myle.QuotationQuotationConvertedError` |
| `quotations.quotation.already-invoiced` | 409 | `*myle.QuotationQuotationAlreadyInvoicedError` |
| `quotations.quotation.has-deposits` | 409 | `*myle.QuotationQuotationHasDepositsError` |
| `quotations.quotation.not-editable` | 409 | `*myle.QuotationQuotationNotEditableError` |
| `quotations.quotation.foreign-article` | 422 | `*myle.QuotationQuotationForeignArticleError` |
| `quotations.quotation.out-of-scope-reference` | 422 | `*myle.QuotationQuotationOutOfScopeReferenceError` |
| `quotations.quotation.recipient-unsubscribed` | — | `*myle.QuotationQuotationRecipientUnsubscribedError` |
| `orders.order.transition-refused` | 409 | `*myle.OrderOrderTransitionRefusedError` |
| `orders.order.not-deletable` | 409 | `*myle.OrderOrderNotDeletableError` |
| `orders.order.not-editable` | 409 | `*myle.OrderOrderNotEditableError` |
| `orders.order.foreign-article` | 422 | `*myle.OrderOrderForeignArticleError` |
| `orders.order.out-of-scope-reference` | 422 | `*myle.OrderOrderOutOfScopeReferenceError` |
| `orders.order.already-invoiced` | 409 | `*myle.OrderOrderAlreadyInvoicedError` |
| `orders.order.has-deposits` | 409 | `*myle.OrderOrderHasDepositsError` |
| `orders.order.shop-billed` | 409 | `*myle.OrderOrderShopBilledError` |
| `orders.order.recipient-unsubscribed` | — | `*myle.OrderOrderRecipientUnsubscribedError` |
| `delivery-notes.delivery-note.not-deletable` | 409 | `*myle.DeliveryNoteDeliveryNoteNotDeletableError` |
| `delivery-notes.delivery-note.not-editable` | 409 | `*myle.DeliveryNoteDeliveryNoteNotEditableError` |
| `delivery-notes.delivery-note.foreign-article` | 422 | `*myle.DeliveryNoteDeliveryNoteForeignArticleError` |
| `delivery-notes.delivery-note.out-of-scope-reference` | 422 | `*myle.DeliveryNoteDeliveryNoteOutOfScopeReferenceError` |
| `delivery-notes.delivery-note.already-invoiced` | 409 | `*myle.DeliveryNoteDeliveryNoteAlreadyInvoicedError` |
| `delivery-notes.delivery-note.billed-with-order` | 409 | `*myle.DeliveryNoteDeliveryNoteBilledWithOrderError` |
| `delivery-notes.delivery-note.deposit-draft-pending` | 409 | `*myle.DeliveryNoteDeliveryNoteDepositDraftPendingError` |
| `delivery-notes.delivery-note.recipient-unsubscribed` | — | `*myle.DeliveryNoteDeliveryNoteRecipientUnsubscribedError` |
| `delivery-notes.delivery-note.lot-blocked` | 409 | `*myle.DeliveryNoteDeliveryNoteLotBlockedError` |
| `expenses.expense.already-booked` | 409 | `*myle.ExpenseExpenseAlreadyBookedError` |
| `expenses.expense.refused` | 409 | `*myle.ExpenseExpenseRefusedError` |
| `expenses.expense.changed` | 409 | `*myle.ExpenseExpenseChangedError` |
| `expenses.expense.amount-mismatch` | 422 | `*myle.ExpenseExpenseAmountMismatchError` |
| `expenses.expense.missing-total` | 422 | `*myle.ExpenseExpenseMissingTotalError` |
| `expenses.expense.missing-euro-total` | 422 | `*myle.ExpenseExpenseMissingEuroTotalError` |
| `expenses.expense.reverse-charge-with-vat` | 422 | `*myle.ExpenseExpenseReverseChargeWithVatError` |
| `expenses.expense.vat-justification-missing` | 422 | `*myle.ExpenseExpenseVatJustificationMissingError` |
| `expenses.expense.duplicate-einvoice` | 409 | `*myle.ExpenseExpenseDuplicateEinvoiceError` |
| `expenses.expense.not-bookable` | 422 | `*myle.ExpenseExpenseNotBookableError` |
| `expenses.expense.reimbursed` | 409 | `*myle.ExpenseExpenseReimbursedError` |
| `expenses.expense.retained` | 409 | `*myle.ExpenseExpenseRetainedError` |
| `expenses.expense.duplicate` | 409 | `*myle.ExpenseExpenseDuplicateError` |
| `expenses.expense.type-not-allowed` | 415 | `*myle.ExpenseExpenseTypeNotAllowedError` |
| `expenses.expense.no-document` | 404 | `*myle.ExpenseExpenseNoDocumentError` |
| `expenses.expense.not-rotatable` | 415 | `*myle.ExpenseExpenseNotRotatableError` |
| `expenses.expense.image-too-large` | 413 | `*myle.ExpenseExpenseImageTooLargeError` |
| `expenses.expense.shared-demo-asset` | 409 | `*myle.ExpenseExpenseSharedDemoAssetError` |
| `expenses.reimbursement.plan-changed` | 409 | `*myle.ExpenseReimbursementPlanChangedError` |
| `expenses.reimbursement.claimant-account` | 422 | `*myle.ExpenseReimbursementClaimantAccountError` |
| `expenses.reimbursement.payer-account` | 422 | `*myle.ExpenseReimbursementPayerAccountError` |
| `expenses.reimbursement.bank-matched` | 409 | `*myle.ExpenseReimbursementBankMatchedError` |
| `expenses.mileage.trip-claimed` | 409 | `*myle.ExpenseMileageTripClaimedError` |
| `expenses.mileage.nothing-to-claim` | 409 | `*myle.ExpenseMileageNothingToClaimError` |
| `expenses.mileage.nothing-to-regularize` | 409 | `*myle.ExpenseMileageNothingToRegularizeError` |
| `expenses.mileage.changed` | 409 | `*myle.ExpenseMileageChangedError` |
| `expenses.inbound-mail.disabled` | 404 | `*myle.ExpenseInboundMailDisabledError` |
| `journal.journal-note.not-author` | 403 | `*myle.JournalJournalNoteNotAuthorError` |
| `journal.journal-note.empty` | 422 | `*myle.JournalJournalNoteEmptyError` |
| `journal.journal-note.source-deleted` | 409 | `*myle.JournalJournalNoteSourceDeletedError` |
| `journal.journal-note.source-ephemeral` | 409 | `*myle.JournalJournalNoteSourceEphemeralError` |
| `journal.journal-note.too-many-tags` | 422 | `*myle.JournalJournalNoteTooManyTagsError` |
| `journal.reaction.invalid-emoji` | 422 | `*myle.JournalReactionInvalidEmojiError` |
| `journal.attachment.type-not-allowed` | 415 | `*myle.JournalAttachmentTypeNotAllowedError` |
| `journal.attachment.file-too-large` | 413 | `*myle.JournalAttachmentFileTooLargeError` |
| `journal.attachment.storage-quota-exceeded` | 413 | `*myle.JournalAttachmentStorageQuotaExceededError` |
| `journal.attachment.demo-read-only` | 403 | `*myle.JournalAttachmentDemoReadOnlyError` |
| `journal.attachment.not-audio` | 422 | `*myle.JournalAttachmentNotAudioError` |
| `journal.attachment.expired` | 410 | `*myle.JournalAttachmentExpiredError` |
| `journal.attachment.no-transcript` | 404 | `*myle.JournalAttachmentNoTranscriptError` |
| `journal.attachment.not-note-author` | 403 | `*myle.JournalAttachmentNotNoteAuthorError` |
| `journal.attachment.not-rotatable` | 415 | `*myle.JournalAttachmentNotRotatableError` |
| `journal.attachment.image-too-large` | 413 | `*myle.JournalAttachmentImageTooLargeError` |
| `journal.attachment.shared-demo-asset` | 409 | `*myle.JournalAttachmentSharedDemoAssetError` |
| `journal.attachment.changed` | 409 | `*myle.JournalAttachmentChangedError` |
| `chat.channel.access-required` | 403 | `*myle.ChatChannelAccessRequiredError` |
| `chat.channel.join-required` | 403 | `*myle.ChatChannelJoinRequiredError` |
| `chat.channel.admin-required` | 403 | `*myle.ChatChannelAdminRequiredError` |
| `chat.channel.default-channel` | 409 | `*myle.ChatChannelDefaultChannelError` |
| `chat.channel.name-taken` | 409 | `*myle.ChatChannelNameTakenError` |
| `chat.channel.archived` | 409 | `*myle.ChatChannelArchivedError` |
| `chat.message.not-sender` | 403 | `*myle.ChatMessageNotSenderError` |
| `chat.message.system-message` | 409 | `*myle.ChatMessageSystemMessageError` |
| `chat.message.deleted` | 409 | `*myle.ChatMessageDeletedError` |
| `chat.message.edit-window-expired` | 409 | `*myle.ChatMessageEditWindowExpiredError` |
| `chat.message.empty` | 422 | `*myle.ChatMessageEmptyError` |
| `chat.message.consigned-in-journal` | 409 | `*myle.ChatMessageConsignedInJournalError` |
| `chat.message.own-message` | 422 | `*myle.ChatMessageOwnMessageError` |
| `chat.reaction.invalid-emoji` | 422 | `*myle.ChatReactionInvalidEmojiError` |
| `chat.block.self` | 422 | `*myle.ChatBlockSelfError` |
| `chat.attachment.type-not-allowed` | 415 | `*myle.ChatAttachmentTypeNotAllowedError` |
| `chat.attachment.file-too-large` | 413 | `*myle.ChatAttachmentFileTooLargeError` |
| `chat.attachment.storage-quota-exceeded` | 413 | `*myle.ChatAttachmentStorageQuotaExceededError` |
| `chat.attachment.demo-read-only` | 403 | `*myle.ChatAttachmentDemoReadOnlyError` |
| `chat.attachment.not-audio` | 422 | `*myle.ChatAttachmentNotAudioError` |
| `chat.attachment.expired` | 410 | `*myle.ChatAttachmentExpiredError` |
| `chat.attachment.no-transcript` | 404 | `*myle.ChatAttachmentNoTranscriptError` |
| `chat.attachment.not-sender` | 403 | `*myle.ChatAttachmentNotSenderError` |
| `chat.attachment.not-rotatable` | 415 | `*myle.ChatAttachmentNotRotatableError` |
| `chat.attachment.image-too-large` | 413 | `*myle.ChatAttachmentImageTooLargeError` |
| `chat.attachment.shared-demo-asset` | 409 | `*myle.ChatAttachmentSharedDemoAssetError` |
| `chat.attachment.changed` | 409 | `*myle.ChatAttachmentChangedError` |
| `accounting.ledger.tag-scoped` | 403 | `*myle.AccountingLedgerTagScopedError` |
| `accounting.ledger.incomplete` | 409 | `*myle.AccountingLedgerIncompleteError` |
| `accounting.report.period-spans-fiscal-years` | 422 | `*myle.AccountingReportPeriodSpansFiscalYearsError` |
| `accounting.report.too-large` | 422 | `*myle.AccountingReportTooLargeError` |
| `einvoicing.organization.paid-plan-required` | 402 | `*myle.EinvoicingOrganizationPaidPlanRequiredError` |
| `einvoicing.organization.not-subject` | 409 | `*myle.EinvoicingOrganizationNotSubjectError` |
| `einvoicing.connection.not-connected` | 409 | `*myle.EinvoicingConnectionNotConnectedError` |
| `einvoicing.routing-address.not-published` | 422 | `*myle.EinvoicingRoutingAddressNotPublishedError` |
| `einvoicing.einvoice.not-eligible` | 409 | `*myle.EinvoicingEinvoiceNotEligibleError` |
| `einvoicing.einvoice.not-retryable` | 409 | `*myle.EinvoicingEinvoiceNotRetryableError` |
| `einvoicing.einvoice.credit-note-reference-missing` | 409 | `*myle.EinvoicingEinvoiceCreditNoteReferenceMissingError` |
| `einvoicing.incoming-einvoice.already-settled` | 409 | `*myle.EinvoicingIncomingEinvoiceAlreadySettledError` |
| `einvoicing.incoming-einvoice.not-on-platform` | 409 | `*myle.EinvoicingIncomingEinvoiceNotOnPlatformError` |
| `einvoicing.incoming-einvoice.not-accepted` | 409 | `*myle.EinvoicingIncomingEinvoiceNotAcceptedError` |
| `payments.account.not-connected` | 409 | `*myle.PaymentAccountNotConnectedError` |
| `payments.account.demo` | 409 | `*myle.PaymentAccountDemoError` |
| `payments.account.suspended` | 409 | `*myle.PaymentAccountSuspendedError` |
| `payments.collection.disabled` | 409 | `*myle.PaymentCollectionDisabledError` |
| `payments.collection.paused` | 409 | `*myle.PaymentCollectionPausedError` |
| `payments.plan.collection-required` | 402 | `*myle.PaymentPlanCollectionRequiredError` |
| `payments.mandate.missing` | 409 | `*myle.PaymentMandateMissingError` |
| `payments.mandate.foreign-iban` | 409 | `*myle.PaymentMandateForeignIbanError` |
| `payments.mandate.invitations-throttled` | 429 | `*myle.PaymentMandateInvitationsThrottledError` |
| `payments.debit.not-debitable` | 409 | `*myle.PaymentDebitNotDebitableError` |
| `payments.debit.nothing-due` | 409 | `*myle.PaymentDebitNothingDueError` |
| `payments.debit.below-minimum` | 409 | `*myle.PaymentDebitBelowMinimumError` |
| `payments.debit.above-maximum` | 409 | `*myle.PaymentDebitAboveMaximumError` |
| `payments.debit.quota-reached` | 409 | `*myle.PaymentDebitQuotaReachedError` |
| `payments.refund.nothing-to-refund` | 409 | `*myle.PaymentRefundNothingToRefundError` |

## Retries, concurrency, versions

- Retries (`WithMaxRetries`, 2 by default): network errors and 5xx when the call is safe to repeat (`GET`,
  `PUT`, `DELETE`, or a write with an idempotency key); 429 always, after `Retry-After` (seconds or an HTTP
  date; one above 60 s is not waited for, the error is returned with `RetryAfter`); backoff with jitter.
- Every single resource has `ETag()` and `LastResponse()`. Pass it to `myle.IfMatch` on `Update` / `Delete`:
  if someone changed it since, the call returns `*myle.CorePreconditionFailedError` (412) and changes nothing.
- Each SDK release pins the contract date it was generated against (`myle.APIVersion`, `2026-11-21` here)
  and sends it as `Myle-API-Version`: an API change never changes what this code receives. When the API
  answers an operation with a deprecated behavior (`Deprecation`, `Sunset`), the deprecation handler is
  called once per operation (a line on the standard logger by default).

## Methods

### `client.Rights`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx)` | `GET /rights` | List the rights |

### `client.Articles`

| Method | HTTP | Summary |
|---|---|---|
| `Search(ctx, params)` | `GET /articles` | Search the articles across organizations |

### `client.Companies`

| Method | HTTP | Summary |
|---|---|---|
| `Search(ctx, params)` | `GET /companies` | Search the companies across organizations |

### `client.Invoices`

| Method | HTTP | Summary |
|---|---|---|
| `Search(ctx, params)` | `GET /invoices` | Search the invoices across organizations |

### `client.Quotations`

| Method | HTTP | Summary |
|---|---|---|
| `Search(ctx, params)` | `GET /quotations` | Search the quotations across organizations |

### `client.Orders`

| Method | HTTP | Summary |
|---|---|---|
| `Search(ctx, params)` | `GET /orders` | Search the orders across organizations |

### `client.DeliveryNotes`

| Method | HTTP | Summary |
|---|---|---|
| `Search(ctx, params)` | `GET /delivery-notes` | Search the delivery notes across organizations |

### `client.Me`

| Method | HTTP | Summary |
|---|---|---|
| `Get(ctx)` | `GET /me` | Get the signed-in user |

### `client.Me.APIKeys`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx)` | `GET /me/api-keys` | List my API keys |
| `Create(ctx, params)` | `POST /me/api-keys` | Create a user key |
| `Get(ctx, apiKeyID, params)` | `GET /me/api-keys/{apiKeyId}` | Get one of my API keys |
| `Revoke(ctx, apiKeyID)` | `DELETE /me/api-keys/{apiKeyId}` | Revoke one of my API keys |
| `Update(ctx, apiKeyID, params)` | `PATCH /me/api-keys/{apiKeyId}` | Change one of my API keys |
| `Rotate(ctx, apiKeyID)` | `POST /me/api-keys/{apiKeyId}/rotate` | Rotate one of my API keys |

### `client.Me.Journal`

| Method | HTTP | Summary |
|---|---|---|
| `GetUnreadSummary(ctx)` | `GET /me/journal/unread-summary` | Count what the caller has not read in the journals |

### `client.Me.Chat`

| Method | HTTP | Summary |
|---|---|---|
| `GetMeUnreadSummary(ctx)` | `GET /me/chat/unread-summary` | Count what the caller has not read in the discussions |
| `GetMeInbox(ctx, params)` | `GET /me/chat/inbox` | Get what is waiting for the caller |

### `client.Me.Chat.BlockedUsers`

| Method | HTTP | Summary |
|---|---|---|
| `GetMe(ctx)` | `GET /me/chat/blocked-users` | List the people the caller blocked |
| `BlockChatUser(ctx, userID)` | `PUT /me/chat/blocked-users/{userId}` | Block a person |
| `UnblockChatUser(ctx, userID)` | `DELETE /me/chat/blocked-users/{userId}` | Unblock a person |

### `client.Me.ChatMessages`

| Method | HTTP | Summary |
|---|---|---|
| `GetMe(ctx, params)` | `GET /me/chat-messages` | Search the messages of all the caller's channels |

### `client.Me.ChatChannels`

| Method | HTTP | Summary |
|---|---|---|
| `GetMe(ctx)` | `GET /me/chat-channels` | List the caller's channels |
| `GetMeChatChannel(ctx, chatChannelID)` | `GET /me/chat-channels/{chatChannelId}` | Get a channel |
| `UpdateMe(ctx, chatChannelID, params)` | `PATCH /me/chat-channels/{chatChannelId}` | Edit a channel |
| `Archive(ctx, chatChannelID)` | `POST /me/chat-channels/{chatChannelId}/archive` | Archive a channel |
| `Unarchive(ctx, chatChannelID)` | `POST /me/chat-channels/{chatChannelId}/unarchive` | Restore an archived channel |
| `Join(ctx, chatChannelID)` | `POST /me/chat-channels/{chatChannelId}/join` | Join a public channel |
| `Leave(ctx, chatChannelID)` | `POST /me/chat-channels/{chatChannelId}/leave` | Leave a channel |
| `SetNotificationLevel(ctx, chatChannelID, params)` | `PUT /me/chat-channels/{chatChannelId}/notification-level` | Set the notification level of a channel |
| `MarkRead(ctx, chatChannelID, params)` | `POST /me/chat-channels/{chatChannelId}/mark-read` | Mark a channel read |
| `SignalChatTyping(ctx, chatChannelID)` | `POST /me/chat-channels/{chatChannelId}/typing` | Say the caller is typing in a channel |

### `client.Me.ChatChannels.Members`

| Method | HTTP | Summary |
|---|---|---|
| `Add(ctx, chatChannelID, userID)` | `PUT /me/chat-channels/{chatChannelId}/members/{userId}` | Add a member to a channel |
| `Remove(ctx, chatChannelID, userID)` | `DELETE /me/chat-channels/{chatChannelId}/members/{userId}` | Remove a member from a channel |

### `client.Me.ChatChannels.ReadReceipts`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, chatChannelID)` | `GET /me/chat-channels/{chatChannelId}/read-receipts` | List who has read a channel |

### `client.Me.ChatChannels.Activity`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, chatChannelID, params)` | `GET /me/chat-channels/{chatChannelId}/activity` | Count the messages per day |

### `client.Me.ChatChannels.Messages`

| Method | HTTP | Summary |
|---|---|---|
| `ListChat(ctx, chatChannelID, params)` | `GET /me/chat-channels/{chatChannelId}/messages` | List a channel's messages |
| `CreateChat(ctx, chatChannelID, params)` | `POST /me/chat-channels/{chatChannelId}/messages` | Write a message |
| `GetChat(ctx, chatChannelID, chatMessageID)` | `GET /me/chat-channels/{chatChannelId}/messages/{chatMessageId}` | Get a message |
| `DeleteChat(ctx, chatChannelID, chatMessageID)` | `DELETE /me/chat-channels/{chatChannelId}/messages/{chatMessageId}` | Delete a message |
| `UpdateChat(ctx, chatChannelID, chatMessageID, params)` | `PATCH /me/chat-channels/{chatChannelId}/messages/{chatMessageId}` | Edit a message |
| `ReportChat(ctx, chatChannelID, chatMessageID, params)` | `POST /me/chat-channels/{chatChannelId}/messages/{chatMessageId}/report` | Report a message |
| `GetChatLinkPreview(ctx, chatChannelID, chatMessageID, params)` | `GET /me/chat-channels/{chatChannelId}/messages/{chatMessageId}/link-preview` | Get the card of a link in a message |
| `GetChatThread(ctx, chatChannelID, chatMessageID)` | `GET /me/chat-channels/{chatChannelId}/messages/{chatMessageId}/thread` | Get a thread |
| `FollowChatThread(ctx, chatChannelID, chatMessageID)` | `POST /me/chat-channels/{chatChannelId}/messages/{chatMessageId}/follow-thread` | Follow a thread |
| `UnfollowChatThread(ctx, chatChannelID, chatMessageID)` | `POST /me/chat-channels/{chatChannelId}/messages/{chatMessageId}/unfollow-thread` | Stop following a thread |
| `MarkChatThreadRead(ctx, chatChannelID, chatMessageID, params)` | `POST /me/chat-channels/{chatChannelId}/messages/{chatMessageId}/mark-thread-read` | Mark a thread read |

### `client.Me.ChatChannels.Messages.Reactions`

| Method | HTTP | Summary |
|---|---|---|
| `AddChatMessage(ctx, chatChannelID, chatMessageID, reactionID)` | `PUT /me/chat-channels/{chatChannelId}/messages/{chatMessageId}/reactions/{reactionId}` | React to a message |
| `RemoveChatMessage(ctx, chatChannelID, chatMessageID, reactionID)` | `DELETE /me/chat-channels/{chatChannelId}/messages/{chatMessageId}/reactions/{reactionId}` | Take back a reaction to a message |

### `client.Me.ChatChannels.Attachments`

| Method | HTTP | Summary |
|---|---|---|
| `UploadChat(ctx, chatChannelID, params)` | `POST /me/chat-channels/{chatChannelId}/attachments` | Upload a file to a channel |
| `DeleteChat(ctx, chatChannelID, chatAttachmentID)` | `DELETE /me/chat-channels/{chatChannelId}/attachments/{chatAttachmentId}` | Cancel an upload |
| `GetChatTranscript(ctx, chatChannelID, chatAttachmentID)` | `GET /me/chat-channels/{chatChannelId}/attachments/{chatAttachmentId}/transcript` | Read the transcript of a voice note |
| `RequestChatTranscript(ctx, chatChannelID, chatAttachmentID)` | `POST /me/chat-channels/{chatChannelId}/attachments/{chatAttachmentId}/transcript` | Transcribe a voice note |
| `RotateChat(ctx, chatChannelID, chatAttachmentID, params)` | `POST /me/chat-channels/{chatChannelId}/attachments/{chatAttachmentId}/rotate` | Rotate a photo of a message |

### `client.Me.Presence`

| Method | HTTP | Summary |
|---|---|---|
| `SetMe(ctx, params)` | `PUT /me/presence` | Declare a device's presence |
| `GetMeSettings(ctx)` | `GET /me/presence/settings` | Get the caller's presence settings |
| `UpdateMeSettings(ctx, params)` | `PATCH /me/presence/settings` | Change the caller's presence settings |

### `client.Organization(id)`

| Method | HTTP | Summary |
|---|---|---|
| `Get(ctx)` | `GET /organizations/{id}` | Get an organization |

### `client.Organization(id).APIKeys`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx)` | `GET /organizations/{id}/api-keys` | List the organization's API keys |
| `Create(ctx, params)` | `POST /organizations/{id}/api-keys` | Create an organization key |
| `Get(ctx, apiKeyID)` | `GET /organizations/{id}/api-keys/{apiKeyId}` | Get one of the organization's API keys |
| `Revoke(ctx, apiKeyID)` | `DELETE /organizations/{id}/api-keys/{apiKeyId}` | Revoke one of the organization's API keys |
| `Update(ctx, apiKeyID, params)` | `PATCH /organizations/{id}/api-keys/{apiKeyId}` | Change one of the organization's API keys |
| `Rotate(ctx, apiKeyID)` | `POST /organizations/{id}/api-keys/{apiKeyId}/rotate` | Rotate one of the organization's API keys |

### `client.Organization(id).Articles`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/articles` | List the articles |
| `Create(ctx, params)` | `POST /organizations/{id}/articles` | Create an article |
| `ListTags(ctx)` | `GET /organizations/{id}/articles/tags` | List the articles' tags |
| `Get(ctx, articleID)` | `GET /organizations/{id}/articles/{articleId}` | Get an article |
| `Delete(ctx, articleID)` | `DELETE /organizations/{id}/articles/{articleId}` | Delete an article |
| `Update(ctx, articleID, params)` | `PATCH /organizations/{id}/articles/{articleId}` | Change an article |
| `GetNeighbors(ctx, articleID, params)` | `GET /organizations/{id}/articles/{articleId}/neighbors` | Get an article's neighbors in the list |

### `client.Organization(id).Articles.Barcodes`

| Method | HTTP | Summary |
|---|---|---|
| `Create(ctx, articleID, params)` | `POST /organizations/{id}/articles/{articleId}/barcodes` | Add a barcode to an article |
| `Get(ctx, articleID, barcodeID)` | `GET /organizations/{id}/articles/{articleId}/barcodes/{barcodeId}` | Get a barcode of an article |
| `Delete(ctx, articleID, barcodeID)` | `DELETE /organizations/{id}/articles/{articleId}/barcodes/{barcodeId}` | Remove a barcode from an article |
| `Update(ctx, articleID, barcodeID, params)` | `PATCH /organizations/{id}/articles/{articleId}/barcodes/{barcodeId}` | Change a barcode of an article |

### `client.Organization(id).Companies`

| Method | HTTP | Summary |
|---|---|---|
| `ListTags(ctx)` | `GET /organizations/{id}/companies/tags` | List the companies' tags |
| `GetNeighbors(ctx, companyID, params)` | `GET /organizations/{id}/companies/{companyId}/neighbors` | Get a company's neighbors in a list |
| `List(ctx, params)` | `GET /organizations/{id}/companies` | List the companies |
| `Create(ctx, params)` | `POST /organizations/{id}/companies` | Create a company |
| `Get(ctx, companyID)` | `GET /organizations/{id}/companies/{companyId}` | Get a company |
| `Delete(ctx, companyID)` | `DELETE /organizations/{id}/companies/{companyId}` | Delete a company |
| `Update(ctx, companyID, params)` | `PATCH /organizations/{id}/companies/{companyId}` | Change a company |
| `GetEinvoicingRouting(ctx, companyID)` | `GET /organizations/{id}/companies/{companyId}/einvoicing-routing` | Get a customer's e-invoicing routing |
| `ReplaceEinvoicingRouting(ctx, companyID, params)` | `PUT /organizations/{id}/companies/{companyId}/einvoicing-routing` | Choose a customer's electronic address |
| `GetSepaMandate(ctx, companyID)` | `GET /organizations/{id}/companies/{companyId}/sepa-mandate` | Get a customer's SEPA mandate |

### `client.Organization(id).Companies.EmailAddresses`

| Method | HTTP | Summary |
|---|---|---|
| `Create(ctx, companyID, params)` | `POST /organizations/{id}/companies/{companyId}/email-addresses` | Add an e-mail address to a company |
| `Delete(ctx, companyID, companyEmailAddressID)` | `DELETE /organizations/{id}/companies/{companyId}/email-addresses/{companyEmailAddressId}` | Remove an e-mail address from a company |
| `Update(ctx, companyID, companyEmailAddressID, params)` | `PATCH /organizations/{id}/companies/{companyId}/email-addresses/{companyEmailAddressId}` | Change an e-mail address of a company |
| `Resubscribe(ctx, companyID, companyEmailAddressID)` | `POST /organizations/{id}/companies/{companyId}/email-addresses/{companyEmailAddressId}/resubscribe` | Subscribe an e-mail address of a company again |

### `client.Organization(id).Companies.PostalAddresses`

| Method | HTTP | Summary |
|---|---|---|
| `Create(ctx, companyID, params)` | `POST /organizations/{id}/companies/{companyId}/postal-addresses` | Add a postal address to a company |
| `Get(ctx, companyID, postalAddressID)` | `GET /organizations/{id}/companies/{companyId}/postal-addresses/{postalAddressId}` | Get a postal address of a company |
| `Delete(ctx, companyID, postalAddressID)` | `DELETE /organizations/{id}/companies/{companyId}/postal-addresses/{postalAddressId}` | Remove a postal address from a company |
| `Update(ctx, companyID, postalAddressID, params)` | `PATCH /organizations/{id}/companies/{companyId}/postal-addresses/{postalAddressId}` | Change a postal address of a company |

### `client.Organization(id).Companies.SepaMandate`

| Method | HTTP | Summary |
|---|---|---|
| `CreateInvitation(ctx, companyID, params)` | `POST /organizations/{id}/companies/{companyId}/sepa-mandate/invitation` | Invite a customer to sign a SEPA mandate |
| `Revoke(ctx, companyID)` | `POST /organizations/{id}/companies/{companyId}/sepa-mandate/revoke` | Revoke a customer's SEPA mandate |

### `client.Organization(id).Invoices`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/invoices` | List the invoices |
| `Create(ctx, params)` | `POST /organizations/{id}/invoices` | Create a draft invoice |
| `ListTags(ctx)` | `GET /organizations/{id}/invoices/tags` | List the invoices' tags |
| `GetEligibility(ctx, params)` | `GET /organizations/{id}/invoices/eligibility` | Count what each batch would act on |
| `Get(ctx, invoiceID)` | `GET /organizations/{id}/invoices/{invoiceId}` | Get an invoice |
| `DownloadPDF(ctx, invoiceID, params)` | `GET /organizations/{id}/invoices/{invoiceId}` (`Accept: application/pdf`) | Get an invoice as a PDF file |
| `Delete(ctx, invoiceID)` | `DELETE /organizations/{id}/invoices/{invoiceId}` | Delete a draft invoice |
| `Update(ctx, invoiceID, params)` | `PATCH /organizations/{id}/invoices/{invoiceId}` | Change a draft invoice |
| `GetNeighbors(ctx, invoiceID, params)` | `GET /organizations/{id}/invoices/{invoiceId}/neighbors` | Get an invoice's neighbors in the list |
| `Validate(ctx, invoiceID)` | `POST /organizations/{id}/invoices/{invoiceId}/validate` | Validate an invoice |
| `BatchValidate(ctx, params)` | `POST /organizations/{id}/invoices/batch-validate` | Validate several invoices |
| `BatchShare(ctx, params)` | `POST /organizations/{id}/invoices/batch-share` | Mark several invoices as handed to their customers |
| `BatchCreatePayments(ctx, params)` | `POST /organizations/{id}/invoices/batch-payments` | Record payments on several invoices |
| `BatchCreateCreditNotes(ctx, params)` | `POST /organizations/{id}/invoices/batch-credit-notes` | Cancel several invoices with credit notes |
| `BatchDuplicate(ctx, params)` | `POST /organizations/{id}/invoices/batch-duplicate` | Duplicate several invoices as drafts |
| `Send(ctx, invoiceID, params)` | `POST /organizations/{id}/invoices/{invoiceId}/send` | Send an invoice by e-mail |
| `Edit(ctx, invoiceID, params)` | `POST /organizations/{id}/invoices/{invoiceId}/edit` | Change a draft's lines, customer or description |
| `GetEditability(ctx, invoiceID)` | `GET /organizations/{id}/invoices/{invoiceId}/editability` | Tell whether a draft can still be changed |
| `Share(ctx, invoiceID, params)` | `POST /organizations/{id}/invoices/{invoiceId}/share` | Mark an invoice as handed to its customer |
| `MarkLost(ctx, invoiceID)` | `POST /organizations/{id}/invoices/{invoiceId}/mark-lost` | Write an invoice off as lost |
| `Unpay(ctx, invoiceID)` | `POST /organizations/{id}/invoices/{invoiceId}/unpay` | Take an invoice back to unpaid |
| `Reinvoice(ctx, invoiceID)` | `POST /organizations/{id}/invoices/{invoiceId}/reinvoice` | Re-bill a credit note as a new draft |
| `SetCorrectedInvoice(ctx, invoiceID, params)` | `POST /organizations/{id}/invoices/{invoiceId}/set-corrected-invoice` | Name the invoice a credit note corrects |
| `GetEinvoice(ctx, invoiceID)` | `GET /organizations/{id}/invoices/{invoiceId}/einvoice` | Get an invoice's e-invoice |
| `SubmitEinvoice(ctx, invoiceID)` | `POST /organizations/{id}/invoices/{invoiceId}/submit-einvoice` | Submit an invoice through the e-invoicing network |
| `Debit(ctx, invoiceID)` | `POST /organizations/{id}/invoices/{invoiceId}/debit` | Debit an invoice by SEPA |
| `Refund(ctx, invoiceID)` | `POST /organizations/{id}/invoices/{invoiceId}/refund` | Refund an invoice's Stripe payments |
| `GetPaymentStatus(ctx, invoiceID)` | `GET /organizations/{id}/invoices/{invoiceId}/payment-status` | Get an invoice's payment status |

### `client.Organization(id).Invoices.CreditNotes`

| Method | HTTP | Summary |
|---|---|---|
| `Create(ctx, invoiceID)` | `POST /organizations/{id}/invoices/{invoiceId}/credit-notes` | Cancel an invoice with a credit note |

### `client.Organization(id).Invoices.CorrectableInvoices`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, invoiceID, params)` | `GET /organizations/{id}/invoices/{invoiceId}/correctable-invoices` | List the invoices a credit note can correct |

### `client.Organization(id).Invoices.StatusHistory`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, invoiceID)` | `GET /organizations/{id}/invoices/{invoiceId}/status-history` | List an invoice's status history |

### `client.Organization(id).Invoices.Payments`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, invoiceID)` | `GET /organizations/{id}/invoices/{invoiceId}/payments` | List an invoice's payments |
| `Create(ctx, invoiceID, params)` | `POST /organizations/{id}/invoices/{invoiceId}/payments` | Record a payment on an invoice |
| `Get(ctx, invoiceID, paymentID)` | `GET /organizations/{id}/invoices/{invoiceId}/payments/{paymentId}` | Get a payment of an invoice |
| `Delete(ctx, invoiceID, paymentID)` | `DELETE /organizations/{id}/invoices/{invoiceId}/payments/{paymentId}` | Remove a payment of an invoice |

### `client.Organization(id).Quotations`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/quotations` | List the quotations |
| `Create(ctx, params)` | `POST /organizations/{id}/quotations` | Create a quotation |
| `ListTags(ctx)` | `GET /organizations/{id}/quotations/tags` | List the quotations' tags |
| `GetEligibility(ctx, params)` | `GET /organizations/{id}/quotations/eligibility` | Count what each batch would act on |
| `Get(ctx, quotationID)` | `GET /organizations/{id}/quotations/{quotationId}` | Get a quotation |
| `DownloadPDF(ctx, quotationID)` | `GET /organizations/{id}/quotations/{quotationId}` (`Accept: application/pdf`) | Get a quotation as a PDF file |
| `Delete(ctx, quotationID)` | `DELETE /organizations/{id}/quotations/{quotationId}` | Delete a quotation |
| `Update(ctx, quotationID, params)` | `PATCH /organizations/{id}/quotations/{quotationId}` | Change a quotation |
| `GetNeighbors(ctx, quotationID, params)` | `GET /organizations/{id}/quotations/{quotationId}/neighbors` | Get a quotation's neighbors in the list |
| `Edit(ctx, quotationID, params)` | `POST /organizations/{id}/quotations/{quotationId}/edit` | Change a quotation's lines, customer or description |
| `GetEditability(ctx, quotationID)` | `GET /organizations/{id}/quotations/{quotationId}/editability` | Tell whether a quotation can still be changed |
| `Share(ctx, quotationID)` | `POST /organizations/{id}/quotations/{quotationId}/share` | Mark a quotation as handed to its customer |
| `Approve(ctx, quotationID)` | `POST /organizations/{id}/quotations/{quotationId}/approve` | Record that the customer accepted a quotation |
| `BatchShare(ctx, params)` | `POST /organizations/{id}/quotations/batch-share` | Mark several quotations as handed to their customers |
| `BatchApprove(ctx, params)` | `POST /organizations/{id}/quotations/batch-approve` | Record that customers accepted several quotations |
| `BatchOrder(ctx, params)` | `POST /organizations/{id}/quotations/batch-order` | Turn several accepted quotations into orders |
| `Cancel(ctx, quotationID)` | `POST /organizations/{id}/quotations/{quotationId}/cancel` | Cancel a quotation (refused or withdrawn) |
| `Extend(ctx, quotationID, params)` | `POST /organizations/{id}/quotations/{quotationId}/extend` | Extend a quotation's validity |
| `Order(ctx, quotationID)` | `POST /organizations/{id}/quotations/{quotationId}/order` | Turn an accepted quotation into an order |
| `Invoice(ctx, quotationID)` | `POST /organizations/{id}/quotations/{quotationId}/invoice` | Bill an accepted quotation |
| `Send(ctx, quotationID, params)` | `POST /organizations/{id}/quotations/{quotationId}/send` | Send a quotation by e-mail |

### `client.Organization(id).Quotations.StatusHistory`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, quotationID)` | `GET /organizations/{id}/quotations/{quotationId}/status-history` | List a quotation's status history |

### `client.Organization(id).Orders`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/orders` | List the orders |
| `Create(ctx, params)` | `POST /organizations/{id}/orders` | Create an order |
| `ListTags(ctx)` | `GET /organizations/{id}/orders/tags` | List the orders' tags |
| `GetEligibility(ctx, params)` | `GET /organizations/{id}/orders/eligibility` | Count what each batch would act on |
| `Get(ctx, orderID)` | `GET /organizations/{id}/orders/{orderId}` | Get an order |
| `DownloadPDF(ctx, orderID)` | `GET /organizations/{id}/orders/{orderId}` (`Accept: application/pdf`) | Get an order as a PDF file |
| `Delete(ctx, orderID)` | `DELETE /organizations/{id}/orders/{orderId}` | Delete an order |
| `Update(ctx, orderID, params)` | `PATCH /organizations/{id}/orders/{orderId}` | Change an order |
| `GetNeighbors(ctx, orderID, params)` | `GET /organizations/{id}/orders/{orderId}/neighbors` | Get an order's neighbors in the list |
| `Edit(ctx, orderID, params)` | `POST /organizations/{id}/orders/{orderId}/edit` | Change an order's lines, customer, delivery address or description |
| `GetEditability(ctx, orderID)` | `GET /organizations/{id}/orders/{orderId}/editability` | Tell whether an order can still be changed |
| `Share(ctx, orderID)` | `POST /organizations/{id}/orders/{orderId}/share` | Mark an order as handed to its customer |
| `Approve(ctx, orderID)` | `POST /organizations/{id}/orders/{orderId}/approve` | Record that the customer confirmed an order |
| `MarkWaitingForDelivery(ctx, orderID)` | `POST /organizations/{id}/orders/{orderId}/mark-waiting-for-delivery` | Mark an order as prepared, waiting for its delivery |
| `Cancel(ctx, orderID)` | `POST /organizations/{id}/orders/{orderId}/cancel` | Cancel an order |
| `BatchShare(ctx, params)` | `POST /organizations/{id}/orders/batch-share` | Mark several orders as handed to their customers |
| `BatchApprove(ctx, params)` | `POST /organizations/{id}/orders/batch-approve` | Record that customers confirmed several orders |
| `GetStockAvailability(ctx, orderID)` | `GET /organizations/{id}/orders/{orderId}/stock-availability` | List the stocks an order's goods can leave from |
| `Deliver(ctx, orderID, params)` | `POST /organizations/{id}/orders/{orderId}/deliver` | Deliver an order: make its delivery note |
| `Invoice(ctx, orderID, params)` | `POST /organizations/{id}/orders/{orderId}/invoice` | Bill an order |
| `Send(ctx, orderID, params)` | `POST /organizations/{id}/orders/{orderId}/send` | Send an order by e-mail |

### `client.Organization(id).Orders.StatusHistory`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, orderID)` | `GET /organizations/{id}/orders/{orderId}/status-history` | List an order's status history |

### `client.Organization(id).DeliveryNotes`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/delivery-notes` | List the delivery notes |
| `Create(ctx, params)` | `POST /organizations/{id}/delivery-notes` | Create a delivery note |
| `ListTags(ctx)` | `GET /organizations/{id}/delivery-notes/tags` | List the delivery notes' tags |
| `BatchInvoice(ctx, params)` | `POST /organizations/{id}/delivery-notes/batch-invoice` | Bill several delivery notes: one invoice per customer |
| `Get(ctx, deliveryNoteID)` | `GET /organizations/{id}/delivery-notes/{deliveryNoteId}` | Get a delivery note |
| `DownloadPDF(ctx, deliveryNoteID)` | `GET /organizations/{id}/delivery-notes/{deliveryNoteId}` (`Accept: application/pdf`) | Get a delivery note as a PDF file |
| `Delete(ctx, deliveryNoteID)` | `DELETE /organizations/{id}/delivery-notes/{deliveryNoteId}` | Delete a delivery note |
| `Update(ctx, deliveryNoteID, params)` | `PATCH /organizations/{id}/delivery-notes/{deliveryNoteId}` | Change a delivery note |
| `GetNeighbors(ctx, deliveryNoteID, params)` | `GET /organizations/{id}/delivery-notes/{deliveryNoteId}/neighbors` | Get a delivery note's neighbors in the list |
| `Edit(ctx, deliveryNoteID, params)` | `POST /organizations/{id}/delivery-notes/{deliveryNoteId}/edit` | Change a delivery note's lines, customer, date or description |
| `GetEditability(ctx, deliveryNoteID)` | `GET /organizations/{id}/delivery-notes/{deliveryNoteId}/editability` | Tell whether a delivery note can still be changed |
| `Invoice(ctx, deliveryNoteID)` | `POST /organizations/{id}/delivery-notes/{deliveryNoteId}/invoice` | Bill a delivery note |
| `Send(ctx, deliveryNoteID, params)` | `POST /organizations/{id}/delivery-notes/{deliveryNoteId}/send` | Send a delivery note by e-mail |

### `client.Organization(id).DeliveryNotes.StatusHistory`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, deliveryNoteID)` | `GET /organizations/{id}/delivery-notes/{deliveryNoteId}/status-history` | List a delivery note's status history |

### `client.Organization(id).DeliveryModes`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/delivery-modes` | List the delivery modes |
| `Get(ctx, deliveryModeID)` | `GET /organizations/{id}/delivery-modes/{deliveryModeId}` | Get a delivery mode |

### `client.Organization(id).Expenses`

| Method | HTTP | Summary |
|---|---|---|
| `ListPaidWithOptions(ctx)` | `GET /organizations/{id}/expenses/paid-with-options` | List the cards an expense can be paid with |
| `List(ctx, params)` | `GET /organizations/{id}/expenses` | List the expenses |
| `Create(ctx, params)` | `POST /organizations/{id}/expenses` | Create an expense |
| `Import(ctx, params)` | `POST /organizations/{id}/expenses/import` | Make expenses from a document |
| `ListSupplierSuggestions(ctx, params)` | `GET /organizations/{id}/expenses/supplier-suggestions` | List the supplier suggestions of the expense form |
| `Get(ctx, expenseID)` | `GET /organizations/{id}/expenses/{expenseId}` | Get an expense |
| `Delete(ctx, expenseID)` | `DELETE /organizations/{id}/expenses/{expenseId}` | Delete an expense |
| `Update(ctx, expenseID, params)` | `PATCH /organizations/{id}/expenses/{expenseId}` | Correct an expense |
| `GetNeighbors(ctx, expenseID, params)` | `GET /organizations/{id}/expenses/{expenseId}/neighbors` | Get an expense's neighbors in the list |
| `Submit(ctx, expenseID)` | `POST /organizations/{id}/expenses/{expenseId}/submit` | Submit an expense for review |
| `Approve(ctx, expenseID, params)` | `POST /organizations/{id}/expenses/{expenseId}/approve` | Approve an expense: book it to the ledger |
| `Refuse(ctx, expenseID, params)` | `POST /organizations/{id}/expenses/{expenseId}/refuse` | Refuse an expense |
| `Reextract(ctx, expenseID)` | `POST /organizations/{id}/expenses/{expenseId}/reextract` | Read an expense's document again |
| `GetDocument(ctx, expenseID, params)` | `GET /organizations/{id}/expenses/{expenseId}/document` (`Accept: application/octet-stream`) | Download an expense's document |
| `RotateDocument(ctx, expenseID, params)` | `POST /organizations/{id}/expenses/{expenseId}/document/rotate` | Rotate the photo of a receipt |

### `client.Organization(id).Expenses.Claimants`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx)` | `GET /organizations/{id}/expenses/claimants` | List the people who claim expenses |
| `Get(ctx, userID)` | `GET /organizations/{id}/expenses/claimants/{userId}` | Get a claimant |
| `Update(ctx, userID, params)` | `PATCH /organizations/{id}/expenses/claimants/{userId}` | Set a claimant up |
| `GetSummary(ctx, userID, params)` | `GET /organizations/{id}/expenses/claimants/{userId}/summary` (`Accept: application/pdf`) | Download a person's monthly summary |

### `client.Organization(id).Expenses.Reimbursements`

| Method | HTTP | Summary |
|---|---|---|
| `Preview(ctx, params)` | `POST /organizations/{id}/expenses/reimbursements/preview` | Preview a reimbursement |
| `List(ctx, params)` | `GET /organizations/{id}/expenses/reimbursements` | List the reimbursements |
| `Create(ctx, params)` | `POST /organizations/{id}/expenses/reimbursements` | Reimburse expenses |
| `Get(ctx, expenseReimbursementID)` | `GET /organizations/{id}/expenses/reimbursements/{expenseReimbursementId}` | Get a reimbursement |
| `Cancel(ctx, expenseReimbursementID)` | `POST /organizations/{id}/expenses/reimbursements/{expenseReimbursementId}/cancel` | Cancel a reimbursement |

### `client.Organization(id).Mileage`

| Method | HTTP | Summary |
|---|---|---|
| `GetSummary(ctx, params)` | `GET /organizations/{id}/mileage/summary` | Get a person's year of allowances |
| `CreateClaim(ctx, params)` | `POST /organizations/{id}/mileage/claims` | Claim a month's allowance |
| `CreateRegularization(ctx, params)` | `POST /organizations/{id}/mileage/regularizations` | Regularize a year's allowances |

### `client.Organization(id).Mileage.Vehicles`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/mileage/vehicles` | List the vehicles |
| `Create(ctx, params)` | `POST /organizations/{id}/mileage/vehicles` | Register a vehicle |
| `Get(ctx, mileageVehicleID)` | `GET /organizations/{id}/mileage/vehicles/{mileageVehicleId}` | Get a vehicle |
| `Update(ctx, mileageVehicleID, params)` | `PATCH /organizations/{id}/mileage/vehicles/{mileageVehicleId}` | Change a vehicle |

### `client.Organization(id).Mileage.Trips`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/mileage/trips` | List the trips |
| `Create(ctx, params)` | `POST /organizations/{id}/mileage/trips` | Record a trip |
| `Get(ctx, mileageTripID)` | `GET /organizations/{id}/mileage/trips/{mileageTripId}` | Get a trip |
| `Delete(ctx, mileageTripID)` | `DELETE /organizations/{id}/mileage/trips/{mileageTripId}` | Delete a trip |
| `Update(ctx, mileageTripID, params)` | `PATCH /organizations/{id}/mileage/trips/{mileageTripId}` | Correct a trip |

### `client.Organization(id).InboundMail`

| Method | HTTP | Summary |
|---|---|---|
| `Get(ctx)` | `GET /organizations/{id}/inbound-mail` | Get the deposit mailbox |
| `RegenerateAddress(ctx)` | `POST /organizations/{id}/inbound-mail/regenerate` | Make or replace the deposit address |
| `ListMessages(ctx, params)` | `GET /organizations/{id}/inbound-mail/messages` | List the messages received |

### `client.Organization(id).InboundMail.Senders`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx)` | `GET /organizations/{id}/inbound-mail/senders` | List the trusted senders |
| `Create(ctx, params)` | `POST /organizations/{id}/inbound-mail/senders` | Trust a sender |
| `Delete(ctx, inboundMailSenderID)` | `DELETE /organizations/{id}/inbound-mail/senders/{inboundMailSenderId}` | Forget a sender |

### `client.Organization(id).JournalNotes`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/journal-notes` | List the journal's notes |
| `Create(ctx, params)` | `POST /organizations/{id}/journal-notes` | File a note in the journal |
| `ListPinned(ctx)` | `GET /organizations/{id}/journal-notes/pinned` | List the pinned notes |
| `ListTags(ctx)` | `GET /organizations/{id}/journal-notes/tags` | List the journal's tags |
| `ListActivity(ctx, params)` | `GET /organizations/{id}/journal-notes/activity` | Count the notes per day |
| `ListJournalReadReceipts(ctx)` | `GET /organizations/{id}/journal-notes/read-receipts` | List who has read the journal |
| `MarkJournalRead(ctx, params)` | `POST /organizations/{id}/journal-notes/mark-read` | Mark the journal read |
| `Get(ctx, journalNoteID)` | `GET /organizations/{id}/journal-notes/{journalNoteId}` | Get a journal note |
| `Delete(ctx, journalNoteID)` | `DELETE /organizations/{id}/journal-notes/{journalNoteId}` | Delete a journal note |
| `Update(ctx, journalNoteID, params)` | `PATCH /organizations/{id}/journal-notes/{journalNoteId}` | Edit a journal note |
| `Pin(ctx, journalNoteID)` | `POST /organizations/{id}/journal-notes/{journalNoteId}/pin` | Pin a journal note |
| `Unpin(ctx, journalNoteID)` | `POST /organizations/{id}/journal-notes/{journalNoteId}/unpin` | Unpin a journal note |

### `client.Organization(id).JournalNotes.Revisions`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, journalNoteID)` | `GET /organizations/{id}/journal-notes/{journalNoteId}/revisions` | List a journal note's prior versions |

### `client.Organization(id).JournalNotes.Reactions`

| Method | HTTP | Summary |
|---|---|---|
| `Add(ctx, journalNoteID, reactionID)` | `PUT /organizations/{id}/journal-notes/{journalNoteId}/reactions/{reactionId}` | React to a journal note |
| `Remove(ctx, journalNoteID, reactionID)` | `DELETE /organizations/{id}/journal-notes/{journalNoteId}/reactions/{reactionId}` | Take back a reaction to a journal note |

### `client.Organization(id).Einvoicing`

| Method | HTTP | Summary |
|---|---|---|
| `Get(ctx)` | `GET /organizations/{id}/einvoicing` | Get the organization's e-invoicing |
| `Connect(ctx)` | `POST /organizations/{id}/einvoicing/connect` | Start connecting the organization to SuperPDP |
| `Disconnect(ctx)` | `POST /organizations/{id}/einvoicing/disconnect` | Disconnect the organization from SuperPDP |
| `Sync(ctx)` | `POST /organizations/{id}/einvoicing/sync` | Read the verification statuses from SuperPDP |
| `GetAddress(ctx)` | `GET /organizations/{id}/einvoicing/address` | Get the organization's electronic address |
| `ReplaceAddress(ctx, params)` | `PUT /organizations/{id}/einvoicing/address` | Choose the organization's electronic address |

### `client.Organization(id).Einvoices`

| Method | HTTP | Summary |
|---|---|---|
| `ListOutgoingFailures(ctx)` | `GET /organizations/{id}/einvoices/outgoing-failures` | List the failed submissions |

### `client.Organization(id).IncomingEinvoices`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/incoming-einvoices` | List the incoming e-invoices |
| `Get(ctx, incomingEinvoiceID)` | `GET /organizations/{id}/incoming-einvoices/{incomingEinvoiceId}` | Get an incoming e-invoice |
| `DownloadPDF(ctx, incomingEinvoiceID)` | `GET /organizations/{id}/incoming-einvoices/{incomingEinvoiceId}` (`Accept: application/pdf`) | Get an incoming e-invoice as a PDF file |
| `DownloadXML(ctx, incomingEinvoiceID)` | `GET /organizations/{id}/incoming-einvoices/{incomingEinvoiceId}` (`Accept: application/xml`) | Get an incoming e-invoice as a XML file |
| `Accept(ctx, incomingEinvoiceID)` | `POST /organizations/{id}/incoming-einvoices/{incomingEinvoiceId}/accept` | Accept an incoming e-invoice |
| `Refuse(ctx, incomingEinvoiceID, params)` | `POST /organizations/{id}/incoming-einvoices/{incomingEinvoiceId}/refuse` | Refuse an incoming e-invoice |
| `Dispute(ctx, incomingEinvoiceID, params)` | `POST /organizations/{id}/incoming-einvoices/{incomingEinvoiceId}/dispute` | Dispute an incoming e-invoice |
| `AcceptPartially(ctx, incomingEinvoiceID, params)` | `POST /organizations/{id}/incoming-einvoices/{incomingEinvoiceId}/accept-partially` | Accept an incoming e-invoice in part |
| `MarkPaid(ctx, incomingEinvoiceID, params)` | `POST /organizations/{id}/incoming-einvoices/{incomingEinvoiceId}/mark-paid` | Mark an incoming e-invoice paid |

### `client.Organization(id).PaymentsAccount`

| Method | HTTP | Summary |
|---|---|---|
| `Get(ctx)` | `GET /organizations/{id}/payments-account` | Get the organization's Stripe account |
| `StartOnboarding(ctx, params)` | `POST /organizations/{id}/payments-account/onboarding` | Start or resume the Stripe onboarding |
| `CreateDashboardLink(ctx)` | `POST /organizations/{id}/payments-account/dashboard-link` | Open the Stripe dashboard |
| `GetOnlinePaymentSetting(ctx)` | `GET /organizations/{id}/payments-account/online-payment` | Get the online payment of invoices |
| `ReplaceOnlinePaymentSetting(ctx, params)` | `PUT /organizations/{id}/payments-account/online-payment` | Turn the online payment of invoices on or off |
| `ListSepaFees(ctx, params)` | `GET /organizations/{id}/payments-account/sepa-fees` | List the SEPA debits' fees |
| `GetSepaQuota(ctx)` | `GET /organizations/{id}/payments-account/sepa-quota` | Get the SEPA quota |

### `client.Organization(id).ChartAccounts`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx)` | `GET /organizations/{id}/chart-accounts` | List the chart of accounts |

### `client.Organization(id).ChartAccountMappings`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx)` | `GET /organizations/{id}/chart-account-mappings` | List the account mappings |

### `client.Organization(id).JournalEntries`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/journal-entries` | List the journal entries |
| `Get(ctx, journalEntryID)` | `GET /organizations/{id}/journal-entries/{journalEntryId}` | Get a journal entry |

### `client.Organization(id).JournalLines`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/journal-lines` | List the journal lines |

### `client.Organization(id).FiscalYears`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx)` | `GET /organizations/{id}/fiscal-years` | List the fiscal years |
| `Get(ctx, fiscalYearID)` | `GET /organizations/{id}/fiscal-years/{fiscalYearId}` | Get a fiscal year |

### `client.Organization(id).Reports`

| Method | HTTP | Summary |
|---|---|---|
| `GetTrialBalance(ctx, params)` | `GET /organizations/{id}/reports/trial-balance` | Get the trial balance |
| `GetGeneralLedger(ctx, params)` | `GET /organizations/{id}/reports/general-ledger` | Get the general ledger of an account |
| `GetFinancialStatements(ctx, params)` | `GET /organizations/{id}/reports/financial-statements` | Get the financial statements |
| `DownloadPDF(ctx, params)` | `GET /organizations/{id}/reports/financial-statements` (`Accept: application/pdf`) | Get the financial statements as a PDF file |
| `GetVatReturn(ctx, params)` | `GET /organizations/{id}/reports/vat-return` | Get the VAT return |
| `GetFec(ctx, params)` | `GET /organizations/{id}/reports/fec` (`Accept: text/plain`) | Get the FEC |
| `GetLedgerIntegrity(ctx)` | `GET /organizations/{id}/reports/ledger-integrity` | Check the ledger's integrity |
| `GetInvoiceAccountingExport(ctx, params)` | `GET /organizations/{id}/reports/invoice-accounting-export` (`Accept: text/plain`) | Export a period's invoices for an accounting software |

### `client.Organization(id).VatDeclarations`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/vat-declarations` | List a year's VAT declarations |
| `Get(ctx, vatDeclarationID)` | `GET /organizations/{id}/vat-declarations/{vatDeclarationId}` | Get a VAT declaration |
| `GetBoxSources(ctx, vatDeclarationID, params)` | `GET /organizations/{id}/vat-declarations/{vatDeclarationId}/box-sources` | Get the lines behind a box of a VAT declaration |

### `client.Organization(id).JournalAttachments`

| Method | HTTP | Summary |
|---|---|---|
| `Upload(ctx, params)` | `POST /organizations/{id}/journal-attachments` | Upload a file to the logbook |
| `Delete(ctx, journalAttachmentID)` | `DELETE /organizations/{id}/journal-attachments/{journalAttachmentId}` | Cancel an upload |
| `GetTranscript(ctx, journalAttachmentID)` | `GET /organizations/{id}/journal-attachments/{journalAttachmentId}/transcript` | Read the transcript of a voice note |
| `RequestTranscript(ctx, journalAttachmentID)` | `POST /organizations/{id}/journal-attachments/{journalAttachmentId}/transcript` | Transcribe a voice note |
| `Rotate(ctx, journalAttachmentID, params)` | `POST /organizations/{id}/journal-attachments/{journalAttachmentId}/rotate` | Rotate a photo of a note |

### `client.Organization(id).ChatChannels`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/chat-channels` | List the organization's channels |
| `Create(ctx, params)` | `POST /organizations/{id}/chat-channels` | Create a channel |

### `client.Organization(id).ChatDocumentReferences`

| Method | HTTP | Summary |
|---|---|---|
| `List(ctx, params)` | `GET /organizations/{id}/chat-document-references` | Search the documents a message may refer to |

### `client.Organization(id).Presence`

| Method | HTTP | Summary |
|---|---|---|
| `GetOrganization(ctx)` | `GET /organizations/{id}/presence` | Get who is there in an organization |
