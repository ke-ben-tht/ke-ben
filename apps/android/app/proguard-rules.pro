-keep,includedescriptorclasses class com.keben.app.**$$serializer { *; }
-keepclassmembers @kotlinx.serialization.Serializable class com.keben.app.** {
    static ** Companion;
}
-keepclasseswithmembers class com.keben.app.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-dontwarn okhttp3.**
-dontwarn okio.**
-dontwarn com.google.mlkit.**
