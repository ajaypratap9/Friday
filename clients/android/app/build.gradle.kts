plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.ksp)
}

// Offline diagnostics can still run the authenticated polling path without the Google SDK.
val pollOnly = providers.gradleProperty("FRIDAY_POLL_ONLY").orNull == "true"
android {
    sourceSets.getByName("main") {
        kotlin.srcDir(if (pollOnly) "src/polling/java" else "src/voip/java")
    }
    namespace = "com.ajay.friday"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.ajay.friday"
        minSdk = 26
        targetSdk = 35
        val otaCode = (project.findProperty("FRIDAY_VERSION_CODE") as String?)?.toIntOrNull() ?: 8
        val otaName = (project.findProperty("FRIDAY_VERSION_NAME") as String?)?.takeIf { it.isNotBlank() } ?: "0.9.5"
        versionCode = otaCode
        versionName = otaName
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    flavorDimensions += "audience"
    productFlavors {
        create("admin") {
            // Firebase client settings are flavor-specific. Server credentials never enter an APK.
            for (key in listOf("google_app_id", "google_api_key", "gcm_defaultSenderId", "project_id")) {
                val value = project.findProperty("FRIDAY_ADMIN_" + key.uppercase()) as? String
                if (!value.isNullOrBlank()) resValue("string", key, value)
            }
            dimension = "audience"
            buildConfigField("boolean", "IS_TEAMMATE_APP", "false")
            resValue("string", "app_name", "FRIDAY")
        }
        create("teammate") {
            // Firebase client settings are flavor-specific. Server credentials never enter an APK.
            for (key in listOf("google_app_id", "google_api_key", "gcm_defaultSenderId", "project_id")) {
                val value = project.findProperty("FRIDAY_TEAMMATE_" + key.uppercase()) as? String
                if (!value.isNullOrBlank()) resValue("string", key, value)
            }
            dimension = "audience"
            applicationIdSuffix = ".teammate"
            buildConfigField("boolean", "IS_TEAMMATE_APP", "true")
            resValue("string", "app_name", "FRIDAY Team")
        }
    }

    if (!pollOnly) {
        sourceSets.getByName("admin").manifest.srcFile("src/voip/AndroidManifest.xml")
        sourceSets.getByName("teammate").manifest.srcFile("src/voip/AndroidManifest.xml")
    }

    buildTypes {
        release {
            isMinifyEnabled = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        buildConfig = true
        resValues = true
    }

    testOptions {
        unitTests {
            isIncludeAndroidResources = true
        }
    }
}

ksp {
    arg("room.schemaLocation", "$projectDir/schemas")
}

dependencies {
    if (!pollOnly) {
        implementation("com.google.firebase:firebase-messaging:24.1.2")
        implementation("androidx.core:core-telecom:1.0.0")
    }
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.ui)
    implementation(libs.androidx.ui.graphics)
    implementation(libs.androidx.ui.tooling.preview)
    implementation(libs.androidx.material3)
    implementation(libs.androidx.material.icons)

    implementation(libs.androidx.room.runtime)
    implementation(libs.androidx.room.ktx)
    ksp(libs.androidx.room.compiler)

    implementation(libs.kotlinx.coroutines.android)

    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    testImplementation(libs.androidx.test.core)
    testImplementation(libs.androidx.room.testing)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(platform(libs.androidx.compose.bom))
    testImplementation(libs.androidx.ui.test.junit4)

    androidTestImplementation(libs.junit)
    androidTestImplementation(libs.androidx.test.core)
    androidTestImplementation(libs.androidx.test.ext.junit)
    androidTestImplementation(libs.androidx.test.runner)
    androidTestImplementation(libs.kotlinx.coroutines.test)
    androidTestImplementation(platform(libs.androidx.compose.bom))
    androidTestImplementation(libs.androidx.ui.test.junit4)

    debugImplementation(libs.androidx.ui.test.manifest)
}
