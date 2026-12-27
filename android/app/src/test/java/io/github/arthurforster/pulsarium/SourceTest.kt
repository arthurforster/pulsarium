package io.github.arthurforster.pulsarium

import org.junit.Assert.assertEquals
import org.junit.Test

class SourceTest {
    @Test
    fun readsTheAnswer() {
        val json = """{"sources":[{"vendor":"huawei","state":"refused","last":5},{"vendor":"phone","state":"new","last":0}]}"""
        val sources = Source.parse(json)!!
        assertEquals(listOf(Source("huawei", Source.State.REFUSED, 5), Source("phone", Source.State.OK, 0)), sources)
        assertEquals(listOf("Huawei", null), sources.map { it.brand })
        assertEquals(emptyList<Source>(), Source.parse("""{"sources":[]}"""))
    }

    @Test
    fun recognizesAnotherPage() {
        for (text in listOf("", "<html>", "{}", """{"sources":[{}]}""")) {
            assertEquals(text, null, Source.parse(text))
        }
    }
}
