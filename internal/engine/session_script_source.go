package engine

type scriptSourceState struct {
	scriptBase         string
	scriptFetch        ScriptFetcher
	scriptFetchContext ContextScriptFetcher
	moduleFetch        ModuleFetcher
	contentLanguage    string
	documentEncoding   string
	iframeLoader       IFrameDocumentLoader
	iframeFormSubmit   IFrameFormSubmitter
}
