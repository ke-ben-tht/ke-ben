-keep,includedescriptorclasses class com.keben.app.**$$serializer { *; }
-keepclassmembers @kotlinx.serialization.Serializable class com.keben.app.** {
    static ** Companion;
}
-keepclasseswithmembers class com.keben.app.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keepnames class * implements androidx.navigation3.runtime.NavKey
-keep class com.keben.app.** implements androidx.navigation3.runtime.NavKey { *; }
-keepnames class com.keben.app.app.HomeRoute
-keep class com.keben.app.app.HomeRoute$** { *; }
-dontwarn okhttp3.**
-dontwarn okio.**
-assumenosideeffects class android.util.Log {
    public static boolean isLoggable(java.lang.String, int);
    public static int v(...);
    public static int d(...);
    public static int i(...);
}
