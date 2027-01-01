import org.jetbrains.kotlin.gradle.dsl.JvmTarget

// The client, the transcript and the words: plain Kotlin, tested on this
// computer with no Android SDK.
plugins {
    alias(libs.plugins.kotlin.jvm)
    alias(libs.plugins.kotlin.serialization)
}

kotlin {
    compilerOptions {
        jvmTarget = JvmTarget.JVM_17
        allWarningsAsErrors = true
    }
}

java {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
}

dependencies {
    api(libs.coroutines.core)
    implementation(libs.serialization.json)
    implementation(libs.okhttp)
    testImplementation(libs.kotlin.test)
}

tasks.test {
    useJUnitPlatform()
    // The answers a server once gave, and the one the live tests may use.
    inputs.dir(rootDir.resolve("../../testdata/native"))
    systemProperty("fixtures", rootDir.resolve("../../testdata/native").path)
    inputs.property("server", providers.environmentVariable("HUMAGEN_URL").orElse(""))
    testLogging { events("failed", "skipped") }
}
