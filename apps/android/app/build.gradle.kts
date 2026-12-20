import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

// Release signing (spec: keys outside the repository). KBCLOUD_ANDROID_SIGNING names a
// keystore.properties file (storeFile, storePassword, keyAlias, keyPassword) kept elsewhere;
// apps/android/keystore.properties also works and is ignored by Git. Without it the release
// APK/AAB is built unsigned.
val signingProps: Properties? = (System.getenv("KBCLOUD_ANDROID_SIGNING")?.let { file(it) } ?: rootProject.file("keystore.properties"))
    .takeIf { it.isFile }
    ?.let { f -> Properties().apply { f.inputStream().use { load(it) } } }

// -Pkbcloud.play=true: build for Google Play, which updates the app itself, so the
// in-app installer permission (ADR-0038) is left out of the manifest.
val forPlay = (findProperty("kbcloud.play") as String?) == "true"

android {
    namespace = "com.castrolabs.kbcloud"
    // Current AndroidX/OkHttp releases require compiling against 37.2; the app
    // still targets 36 and runs from Android 10 (minSdk 29).
    compileSdk {
        version = release(37) {
            minorApiLevel = 2
        }
    }

    defaultConfig {
        applicationId = "com.castrolabs.kbcloud"
        minSdk = 29 // Android 10
        targetSdk = 36
        versionCode = 1
        versionName = "0.3.0-dev"
    }

    signingConfigs {
        if (signingProps != null) {
            create("release") {
                storeFile = file(signingProps.getProperty("storeFile"))
                storePassword = signingProps.getProperty("storePassword")
                keyAlias = signingProps.getProperty("keyAlias")
                keyPassword = signingProps.getProperty("keyPassword")
            }
        }
    }

    sourceSets {
        if (forPlay) getByName("release").manifest.srcFile("src/play/AndroidManifest.xml")
    }

    buildTypes {
        release {
            if (signingProps != null) signingConfig = signingConfigs.getByName("release")
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
        // Optimized like the release (R8, resources shrunk: a few MB instead of ~37) but signed
        // with the debug key, so it can be handed to testers. Not a publication build.
        create("preview") {
            initWith(getByName("release"))
            signingConfig = signingConfigs.getByName("debug")
            applicationIdSuffix = ".preview"
            versionNameSuffix = "-preview"
            matchingFallbacks += listOf("release")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
    }

    testOptions {
        unitTests.isIncludeAndroidResources = true // Robolectric screen tests
        unitTests.all {
            // Integration tests start a real kbcloud-server when this points to the binary.
            it.environment("KBCLOUD_SERVER_BIN", System.getenv("KBCLOUD_SERVER_BIN") ?: "")
            // Screen tests save PNG captures here (CI uploads them as an artifact).
            it.environment("KBCLOUD_SNAPSHOT_DIR", System.getenv("KBCLOUD_SNAPSHOT_DIR") ?: layout.buildDirectory.dir("screens").get().asFile.path)
        }
    }
}

// The same translation catalogs as the server panel and the Windows apps.
androidComponents {
    onVariants { variant ->
        variant.sources.assets?.addStaticSourceDirectory("../../../packages/i18n/locales")
    }
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.work.runtime.ktx)
    implementation(platform(libs.compose.bom))
    implementation(libs.compose.ui)
    implementation(libs.compose.material3)
    implementation(libs.compose.ui.tooling.preview)
    implementation(libs.okhttp)
    implementation(libs.kotlinx.serialization.json)
    implementation(libs.kotlinx.coroutines.android)
    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    testImplementation(platform(libs.compose.bom))
    testImplementation(libs.compose.ui.test.junit4)
    testImplementation(libs.androidx.work.testing)
    debugImplementation(libs.compose.ui.test.manifest)
}
