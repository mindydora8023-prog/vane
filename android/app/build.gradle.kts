plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    // The generated R class lives in the package the sources are in. Setting it to
    // dev.vane.android would work, but then every Kotlin file would import a package none
    // of its own code is in. The applicationId below is what the phone shows and what the
    // Play listing would carry; it is deliberately a different thing.
    namespace = "dev.vane"
    compileSdk = 35

    defaultConfig {
        applicationId = "dev.vane.android"
        minSdk = 29
        targetSdk = 35
        versionCode = 2
        versionName = "0.2.0-beta"

        // Phase 3A ships one architecture on purpose. arm64-v8a covers every phone this is
        // for, and an armeabi-v7a build would need its own ELF alignment check, its own
        // mihomo build, and twice the APK - all before the VPN has been proved to work
        // once.
        ndk {
            abiFilters += "arm64-v8a"
        }
    }

    buildFeatures {
        // AIDL is how the UI in the main process talks to the core in :vpn. It is off by
        // default in AGP 8.
        aidl = true
        buildConfig = true
        compose = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    packaging {
        jniLibs {
            // The library must be stored uncompressed and page aligned. Legacy packaging
            // extracts native libraries at install time, which defeats Android 15's 16 KB
            // page support: the loader needs the file mapped directly from the APK, at the
            // alignment the linker was told to produce.
            useLegacyPackaging = false
        }
        resources {
            // The rule data is read by the Go core, not by Android, so shrinking or
            // rewriting it would corrupt files whose SHA-256 the app verifies.
            excludes += setOf("META-INF/*.version", "META-INF/LICENSE*", "META-INF/NOTICE*")
        }
    }

    sourceSets {
        getByName("main") {
            kotlin.srcDirs("src/main/kotlin")
            // The .so comes from `go build -buildmode=c-shared`, and the rule data from
            // scripts/fetch-android-assets.sh. Both are gitignored build outputs, so a
            // clean checkout produces neither until the CI steps that make them run.
            jniLibs.srcDirs("src/main/jniLibs")
            assets.srcDirs("src/main/assets")
        }
        getByName("test") {
            // JVM tests for the state rules: they must run without an emulator, because CI
            // has none and the two bugs they cover were invisible on a green build.
            kotlin.srcDirs("src/test/kotlin")
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            // No signing config yet: Phase 3 produces a debug APK for CI. Shipping needs
            // a key that is not in this repository.
        }
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("androidx.activity:activity-ktx:1.9.3")
    implementation("androidx.activity:activity-compose:1.9.3")

    // One BOM decides every Compose version, so a mismatch between the compiler plugin and
    // a library cannot happen silently.
    implementation(platform("androidx.compose:compose-bom:2024.12.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-graphics")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    // Icons only, not the extended bundle: the extended one is thousands of vectors and
    // adds megabytes to an APK that already carries 18 MB of rule data.
    implementation("androidx.compose.material:material-icons-core")

    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.8.7")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.8.7")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.8.7")

    // OkHttp rather than HttpURLConnection: the event stream is a WebSocket, and the
    // platform's HTTP stack has no WebSocket client at all.
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")

    testImplementation("junit:junit:4.13.2")
    // The recovery rules are coroutines, so their schedule has to be driven deterministically
    // rather than by sleeping.
    testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.9.0")
}
