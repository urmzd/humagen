package com.withhumagen.app

import okhttp3.Cookie
import okhttp3.CookieJar
import okhttp3.FormBody
import okhttp3.HttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody

/** What a person does in their browser to sign in at the development provider, as the admin it lists. */
internal class Browser {
    private val jar = object : CookieJar {
        private val kept = mutableMapOf<String, Cookie>()
        override fun saveFromResponse(url: HttpUrl, cookies: List<Cookie>) = cookies.forEach { kept[it.name] = it }
        override fun loadForRequest(url: HttpUrl) = kept.values.filter { it.matches(url) }
    }
    private val http = OkHttpClient.Builder().cookieJar(jar).build()

    /** From the page the app opened to the link that opens the app. */
    fun signIn(page: String): String {
        check("The Humagen app on this device" in read(page))
        val provider = onward(read(page, FormBody.Builder().build()))
        val form = FormBody.Builder().add("persona", "mock-admin")
        for (field in HIDDEN.findAll(read(provider))) form.add(field.groupValues[1].plain(), field.groupValues[2].plain())
        return onward(read(provider.substringBefore("/authorize") + "/authorize", form.build()))
    }

    private fun read(url: String, form: RequestBody? = null): String {
        val origin = url.substringBefore("/", "").ifEmpty { url } + "//" + url.substringAfter("//").substringBefore("/")
        val request = Request.Builder().url(url).header("Accept", "text/html")
        if (form != null) request.post(form).header("Origin", origin)
        return http.newCall(request.build()).execute().use { it.body.string() }
    }

    private fun onward(page: String) = checkNotNull(ONWARD.find(page)) { "the page goes nowhere: $page" }.groupValues[1].plain()

    private fun String.plain() = replace("&#43;", "+").replace("&#34;", "\"").replace("&#39;", "'").replace("&amp;", "&")

    private companion object {
        val ONWARD = Regex("""<meta http-equiv="refresh" content="0;url=([^"]+)">""")
        val HIDDEN = Regex("""<input type="hidden" name="([^"]*)" value="([^"]*)">""")
    }
}
