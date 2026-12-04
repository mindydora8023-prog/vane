plugins {
    // Declared once, here, and applied by the module. Two modules pinning two versions of
    // the same plugin is a classpath conflict Gradle reports as an unrelated error.
    id("com.android.application") version "8.7.3" apply false
    id("org.jetbrains.kotlin.android") version "2.0.21" apply false
    // Since Kotlin 2.0 the Compose compiler is a Kotlin plugin, not a compiler extension.
    // It has to be the same version as the Kotlin plugin itself.
    id("org.jetbrains.kotlin.plugin.compose") version "2.0.21" apply false
}
