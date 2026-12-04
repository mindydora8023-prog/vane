plugins {
    // Declared once, here, and applied by the module. Two modules pinning two versions of
    // the same plugin is a classpath conflict Gradle reports as an unrelated error.
    id("com.android.application") version "8.7.3" apply false
    id("org.jetbrains.kotlin.android") version "2.0.21" apply false
}
