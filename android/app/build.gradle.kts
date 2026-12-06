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
        versionCode = 3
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
        dex {
            // The other half of the same reasoning, in the opposite direction: DEX is not
            // memory-mapped out of the APK, so storing it uncompressed buys nothing and
            // costs 24 MB. Compressing it here is a packaging decision, not a code
            // transformation - no R8, no ProGuard, no renaming, so nothing the JNI bridge,
            // the AIDL interface or the DTOs depend on by name can be removed.
            useLegacyPackaging = true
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

    // One key, two build types. A debug APK signed with the same certificate as the
    // release APK can be installed over it and vice versa, so testing a build never costs
    // the VPN authorization and the installed-apps permission that a signature change
    // wipes. The key itself is never in this repository: CI decodes it from a GitHub
    // Secret into the runner's temp directory, and a local build reads it from wherever
    // VANE_KEYSTORE_PATH points. When those variables are absent - a plain `gradle test`
    // on a machine without the key - the default debug key is used and nothing fails.
    val signingKeystorePath = System.getenv("VANE_KEYSTORE_PATH")?.takeIf { it.isNotBlank() }
    val signingStorePassword = System.getenv("VANE_STORE_PASSWORD")?.takeIf { it.isNotBlank() }
    val signingKeyAlias = System.getenv("VANE_KEY_ALIAS")?.takeIf { it.isNotBlank() }
    val signingKeyPassword = System.getenv("VANE_KEY_PASSWORD")?.takeIf { it.isNotBlank() }
    // `file(...)` is the Project's, not `java.io.File`: inside this block `java` is the Gradle
    // java extension, so the fully-qualified name resolves to nothing.
    val signingKeystoreFile = signingKeystorePath?.let { file(it) }
    val hasFixedSigning = signingKeystoreFile?.isFile == true &&
        signingStorePassword != null &&
        signingKeyAlias != null &&
        signingKeyPassword != null

    signingConfigs {
        if (hasFixedSigning) {
            create("vane") {
                storeFile = signingKeystoreFile
                storePassword = signingStorePassword
                keyAlias = signingKeyAlias
                keyPassword = signingKeyPassword
            }
        }
    }

    buildTypes {
        debug {
            if (hasFixedSigning) {
                signingConfig = signingConfigs.getByName("vane")
            }
        }
        release {
            // Deliberately off. R8 would have to be taught about the JNI exports, the AIDL
            // stub and every DTO name the Go core marshals by field name; a rule set that is
            // one entry short does not fail the build, it fails on the phone at the first
            // call. The size this saves is already taken from the two places that are safe:
            // the stripped native library and compressed DEX.
            isMinifyEnabled = false
            isShrinkResources = false
            if (hasFixedSigning) {
                signingConfig = signingConfigs.getByName("vane")
            }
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
